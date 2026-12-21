#import <Foundation/Foundation.h>
#import <ServiceManagement/ServiceManagement.h>
#import "status_darwin.h"
#include <arpa/inet.h>
#include <errno.h>
#include <poll.h>
#include <sys/socket.h>
#include <time.h>

static int64_t millis(clockid_t clock) {
    return clock_gettime_nsec_np(clock) / 1000000;
}

static BOOL natural(NSNumber *n) {
    return [n isKindOfClass:NSNumber.class] && CFGetTypeID((__bridge CFTypeRef)n) != CFBooleanGetTypeID()
        && strchr("sSiIlLqQ", n.objCType[0]) && [n compare:@0] != NSOrderedAscending;
}

// Recognize only the V1 numeric readings the tray does not display. The
// ordinary Go decoder handles every other patch, including stream gaps.
static BOOL telemetry(NSData *bytes, uint64_t request, RatashSummary *s, int timeout) {
    NSDictionary *frame = [NSJSONSerialization JSONObjectWithData:bytes options:0 error:nil];
    if (![frame isKindOfClass:NSDictionary.class] || ![frame[@"stream"] isEqual:@"status"] ||
        !natural(frame[@"protocol_version"]) || ![frame[@"protocol_version"] isEqual:@1] ||
        !natural(frame[@"request_id"]) || ![frame[@"request_id"] isEqual:@(request)]) return NO;
    NSDictionary *item = frame[@"item"];
    if (![item isKindOfClass:NSDictionary.class] || ![item[@"kind"] isEqual:@"event"] ||
        !natural(item[@"sequence"]) || s->sequence == UINT64_MAX ||
        ![item[@"sequence"] isEqual:@(s->sequence + 1)]) return NO;
    NSNumber *stamp = item[@"timestamp_unix_ms"];
    int64_t now = millis(CLOCK_REALTIME);
    if (!natural(stamp) || stamp.longLongValue < now - timeout || stamp.longLongValue > now + timeout) return NO;

    NSDictionary *event = item[@"event"];
    if (![event isKindOfClass:NSDictionary.class]) return NO;
    RatashSummary next = *s;
    for (NSString *key in event) {
        id value = event[key];
        if ([key isEqual:@"traffic"]) {
            if (![value isKindOfClass:NSDictionary.class]) return NO;
            for (NSString *name in value) {
                NSNumber *field = value[name];
                if ([name isEqual:@"state"] && [field isEqual:@"fresh"]) continue;
                if (!natural(field)) return NO;
                if ([name isEqual:@"upload_bytes_per_second"]) next.up = field.unsignedLongLongValue;
                else if ([name isEqual:@"download_bytes_per_second"]) next.down = field.unsignedLongLongValue;
                else if (![name isEqual:@"sampled_at_unix_ms"]) return NO;
            }
        } else if ([key isEqual:@"supervisor"]) {
            if (![value isKindOfClass:NSDictionary.class] || [value count] != 1 ||
                !natural(value[@"uptime_seconds"])) return NO;
        } else if ([key isEqual:@"connection_count"] && natural(value) && [value longLongValue] >= 0) {
            next.count = [value unsignedLongLongValue];
        } else {
            return NO;
        }
    }
    next.sequence++;
    next.timestamp = stamp.longLongValue;
    *s = next;
    return YES;
}

int ratash_wait_for_change(int fd, uint64_t request, RatashSummary *s, int timeout) {
    uint32_t frame[1024];
    int64_t deadline = millis(CLOCK_MONOTONIC) + timeout;
    struct pollfd watch = {.fd = fd, .events = POLLIN};
    for (;;) {
        int left = (int)(deadline - millis(CLOCK_MONOTONIC));
        if (left <= 0) return 0;
        int ready = poll(&watch, 1, left);
        if (ready < 0 && errno == EINTR) continue;
        if (ready <= 0) return 0;
        // Peek first. Partial, large and unrecognized frames stay on the
        // socket with the original deadline for the normal framing path.
        ssize_t size = recv(fd, frame, sizeof(frame), MSG_PEEK);
        if (size <= 0) return 0;
        left = (int)(deadline - millis(CLOCK_MONOTONIC));
        if (left <= 0 || size < 4 || !frame[0] || ntohl(frame[0]) > size - 4) return left;
        size = ntohl(frame[0]) + 4;
        @autoreleasepool {
            NSData *bytes = [NSData dataWithBytesNoCopy:&frame[1] length:size - 4 freeWhenDone:NO];
            if (!telemetry(bytes, request, s, timeout)) return left;
        }
        if (recv(fd, frame, size, 0) != size) return 0;
        deadline = millis(CLOCK_MONOTONIC) + timeout;
    }
}

// The service query can block on XPC. Read on the settings worker while the
// first frame is drawn. User-initiated changes stay with MyGo.
int ratash_open_at_login(void) {
    @autoreleasepool {
        return SMAppService.mainAppService.status == SMAppServiceStatusEnabled;
    }
}
