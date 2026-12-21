#import <Cocoa/Cocoa.h>
#import "meter_darwin.h"

// Transparent, non-interactive views above the sidebar. The MyGo window
// still owns layout, focus, the connection switch and all pointer events.
@interface RatashLabel : NSTextField
@end
@implementation RatashLabel
- (NSView *)hitTest:(NSPoint)point { return nil; }
@end

@interface RatashChart : NSView {
@public
    RatashReading reading;
    NSColor *up, *down;
}
@end

@implementation RatashChart
- (NSView *)hitTest:(NSPoint)point { return nil; }
- (BOOL)isFlipped { return YES; }
- (void)drawRect:(NSRect)dirty {
    CGFloat width = NSWidth(self.bounds) - 6, height = NSHeight(self.bounds) - 4;
    for (int series = 0; series < 2; series++) {
        NSColor *color = series ? down : up;
        const float *values = series ? reading.down : reading.up;
        NSBezierPath *path = [NSBezierPath bezierPath];
        CGFloat last = 0;
        for (int i = 0; i < 45; i++) {
            CGFloat x = i * width / 44, y = height - values[i] * (height - 4);
            if (i == 0) {
                [path moveToPoint:NSMakePoint(x, y)];
            } else {
                CGFloat mid = x - width / 88;
                [path curveToPoint:NSMakePoint(x, y) controlPoint1:NSMakePoint(mid, last)
                     controlPoint2:NSMakePoint(mid, y)];
            }
            last = y;
        }
        [color set];
        path.lineWidth = 1.55;
        [path stroke];
        [path lineToPoint:NSMakePoint(width, height)];
        [path lineToPoint:NSMakePoint(0, height)];
        [path closePath];
        NSGradient *fill = [[NSGradient alloc] initWithStartingColor:[color colorWithAlphaComponent:68./255]
                                                       endingColor:[color colorWithAlphaComponent:4./255]];
        [fill drawInBezierPath:path angle:90];
        [color setFill];
        [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(width - 2.8, last - 2.8, 5.6, 5.6)] fill];
    }
}
@end

@interface RatashMeter : NSObject {
@public
    NSArray<NSView *> *views;
    RatashReading latest;
    BOOL queued;
}
@end
@implementation RatashMeter
@end

uintptr_t ratash_meter_new(uintptr_t window) {
    NSView *host = ((__bridge NSWindow *)(void *)window).contentView;
    if (!host) return 0;
    RatashMeter *meter = [RatashMeter new];
    NSMutableArray *items = [NSMutableArray array];
    for (int i = 0; i < 4; i++) {
        RatashLabel *label = [RatashLabel labelWithString:@""];
        label.font = i == 3 ? [NSFont systemFontOfSize:12 weight:.251]
                            : [NSFont monospacedDigitSystemFontOfSize:12 weight:i ? .272 : 0];
        label.alignment = i ? NSTextAlignmentRight : NSTextAlignmentLeft;
        [items addObject:label];
    }
    [items addObject:[RatashChart new]];
    for (NSView *view in items) {
        view.hidden = YES;
        view.wantsLayer = YES;
        [host addSubview:view];
    }
    meter->views = items;
    return (uintptr_t)CFBridgingRetain(meter);
}

void ratash_meter_close(uintptr_t handle) {
    RatashMeter *meter = CFBridgingRelease((void *)handle);
    for (NSView *view in meter->views) [view removeFromSuperview];
}

void ratash_meter_show(uintptr_t handle, bool active, bool traffic, bool count) {
    RatashMeter *meter = (__bridge RatashMeter *)(void *)handle;
    for (int i = 0; i < 5; i++) {
        meter->views[i].hidden = !active || (i == 3 ? !count : i > 0 && !traffic);
    }
}

static NSColor *rgb(uint32_t color) {
    return [NSColor colorWithSRGBRed:(color >> 16) / 255. green:((color >> 8) & 255) / 255.
                                blue:(color & 255) / 255. alpha:1];
}

void ratash_meter_place(uintptr_t handle, int slot, float x, float y, float w, float h, uint32_t color, uint32_t accent) {
    RatashMeter *meter = (__bridge RatashMeter *)(void *)handle;
    NSView *view = meter->views[slot];
    NSRect frame = NSMakeRect(x, NSHeight(view.superview.bounds) - y - h, w, h);
    if (slot == 4) {
        RatashChart *chart = (RatashChart *)view;
        NSColor *up = rgb(color), *down = rgb(accent);
        if (![chart->up isEqual:up] || ![chart->down isEqual:down]) {
            chart->up = up;
            chart->down = down;
            chart.needsDisplay = YES;
        }
    } else {
        RatashLabel *label = (RatashLabel *)view;
        label.textColor = rgb(color);
        CGFloat width = slot == 3 ? MAX(34, w + 4) : 90;
        frame = NSMakeRect(slot ? NSMaxX(frame) - width + 2 : x - 2, NSMidY(frame) - 8, width, 16);
    }
    if (!NSEqualRects(frame, view.frame)) view.frame = frame;
}

// Only this entry point also runs off the main thread. Copy the bounded
// payload and coalesce bursts. No Go pointers or callbacks cross the queue.
void ratash_meter_post(uintptr_t handle, RatashReading reading) {
    RatashMeter *meter = (__bridge RatashMeter *)(void *)handle;
    @synchronized (meter) {
        if (!memcmp(&meter->latest, &reading, sizeof(reading))) return;
        meter->latest = reading;
        if (meter->queued) return;
        meter->queued = YES;
    }
    dispatch_async(dispatch_get_main_queue(), ^{
        RatashReading frame;
        @synchronized (meter) {
            frame = meter->latest;
            meter->queued = NO;
        }
        for (int i = 0; i < 4; i++) {
            RatashLabel *label = (RatashLabel *)meter->views[i];
            NSString *value = [NSString stringWithUTF8String:(char *)frame.labels[i]];
            if (![label.stringValue isEqual:value]) label.stringValue = value;
        }
        RatashChart *chart = (RatashChart *)meter->views[4];
        if (memcmp(chart->reading.up, frame.up, sizeof(frame.up)) ||
            memcmp(chart->reading.down, frame.down, sizeof(frame.down))) {
            chart->reading = frame;
            chart.needsDisplay = YES;
        }
    });
}
