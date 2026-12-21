// Only target windows owned by the fixture process. No global input or screen captures.
#import <Cocoa/Cocoa.h>
#import <dlfcn.h>
#import <libproc.h>
#import <mach/mach_time.h>

static NSDictionary *window(pid_t pid) {
    NSArray *windows = CFBridgingRelease(CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly, kCGNullWindowID));
    for (NSDictionary *w in windows) {
        if ([w[@"kCGWindowOwnerPID"] intValue] == pid && [w[@"kCGWindowLayer"] intValue] == 0 &&
            [w[@"kCGWindowBounds"][@"Width"] intValue] >= 796) return w;
    }
    return nil;
}

static id attr(id el, NSString *name) {
    CFTypeRef value = NULL;
    AXUIElementCopyAttributeValue((__bridge AXUIElementRef)el, (__bridge CFStringRef)name, &value);
    return CFBridgingRelease(value);
}

static id menuItem(pid_t pid, NSString *name) {
    id app = CFBridgingRelease(AXUIElementCreateApplication(pid));
    for (id bar in attr(attr(app, @"AXMenuBar"), @"AXChildren")) {
        for (id menu in attr(bar, @"AXChildren")) {
            for (id item in attr(menu, @"AXChildren")) {
                NSString *title = attr(item, @"AXTitle");
                if ([title isEqualToString:name]) {
                    return item;
                }
            }
        }
    }
    return nil;
}

int findWindow(pid_t pid) {
    @autoreleasepool {
        NSDictionary *w = window(pid);
        if ([w[@"kCGWindowBounds"][@"Width"] intValue] != 980 ||
            [w[@"kCGWindowBounds"][@"Height"] intValue] != 748) return 0;
        return [w[@"kCGWindowNumber"] intValue];
    }
}

double press(pid_t pid, const char *name) {
    @autoreleasepool {
        id item = menuItem(pid, @(name));
        if (!item) return 0;
        double start = clock_gettime_nsec_np(CLOCK_UPTIME_RAW) / 1e9;
        if (AXUIElementPerformAction((__bridge AXUIElementRef)item, kAXPressAction)) return 0;
        return start;
    }
}

// macOS 15 still exports the synchronous capture function. Poll only the
// specified window, never the desktop. Return -1 when capture is unavailable.
int painted(int wid, int page) {
    typedef CGImageRef (*Capture)(CGRect, CGWindowListOption, CGWindowID, CGWindowImageOption);
    Capture capture = dlsym(RTLD_DEFAULT, "CGWindowListCreateImage");
    if (!capture) return -1;
    CGImageRef image = capture(CGRectNull, kCGWindowListOptionIncludingWindow, wid,
        kCGWindowImageBoundsIgnoreFraming | kCGWindowImageNominalResolution);
    if (!image) return -1;
    // Each region contains an identifying part of the first data row
    // absent from the previous page. The fixture uses the light appearance.
    static const CGRect regions[] = {
        {{652, 223}, {75, 40}},  // selected Node
        {{270, 79}, {116, 17}},  // first Rule String payload
        {{835, 89}, {72, 25}},   // active Profile badge
        {{227, 79}, {105, 15}},  // first connection host
        {{390, 80}, {110, 18}},  // log message
        {{269, 21}, {35, 25}},   // Settings title
    };
    if (page < 0 || page >= 6) { CGImageRelease(image); return -1; }
    CGRect area = regions[page];
    CGImageRef tile = CGImageCreateWithImageInRect(image, area);
    CGImageRelease(image);
    if (!tile) return -1;
    unsigned char pixels[40 * 116 * 4] = {};
    CGColorSpaceRef space = CGColorSpaceCreateDeviceRGB();
    CGContextRef bitmap = CGBitmapContextCreate(pixels, area.size.width, area.size.height,
        8, 4 * area.size.width, space, (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
    CGContextDrawImage(bitmap, CGRectMake(0, 0, area.size.width, area.size.height), tile);
    CGContextRelease(bitmap);
    CGColorSpaceRelease(space);
    CGImageRelease(tile);
    int dark = 0, blue = 0, green = 0;
    for (int i = 0; i < 4 * area.size.width * area.size.height; i += 4) {
        if (pixels[i + 3] < 220) continue;
        if (pixels[i+1] > pixels[i] + 48 && pixels[i+1] > pixels[i+2] + 20) green++;
        if (pixels[i] < 90 && pixels[i+1] < 95 && pixels[i+2] < 100) dark++;
        if (pixels[i] < 100 && pixels[i+2] > 200 && pixels[i+2] - pixels[i+1] > 55) blue++;
    }
    if (page == 0) return blue > 1650;
    if (page == 2) return green > 20;
    return dark > 60;
}

int usage(pid_t pid, double *values) {
    struct rusage_info_v4 r;
    mach_timebase_info_data_t tb;
    mach_timebase_info(&tb);
    if (proc_pid_rusage(pid, RUSAGE_INFO_V4, (rusage_info_t *)&r)) return 0;
    values[0] = (r.ri_user_time + r.ri_system_time) * (double)tb.numer / tb.denom / 1e9;
    values[1] = r.ri_resident_size / 1048576.;
    values[2] = r.ri_phys_footprint / 1048576.;
    values[3] = r.ri_interrupt_wkups;
    values[4] = r.ri_lifetime_max_phys_footprint / 1048576.;
    return 1;
}
