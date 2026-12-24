#import <Cocoa/Cocoa.h>

// MyGo scales a template image to 18 pt. Draw both rows at 2x with a
// constant advance so changing units cannot move adjacent status items.
int ratash_speed(const uint8_t *icon, int size, const uint8_t *up, const uint8_t *down, uint8_t *out, int capacity) {
    @autoreleasepool {
        NSBitmapImageRep *bitmap = [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
            pixelsWide:174 pixelsHigh:36 bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES
            isPlanar:NO colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
        NSGraphicsContext *context = [NSGraphicsContext graphicsContextWithBitmapImageRep:bitmap];
        NSImage *mark = [[NSImage alloc] initWithData:[NSData dataWithBytes:icon length:size]];
        if (!context || !mark) return 0;
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext = context;
        [mark drawInRect:NSMakeRect(0, 0, 36, 36)];
        NSDictionary *attrs = @{NSFontAttributeName: [NSFont monospacedDigitSystemFontOfSize:18 weight:NSFontWeightMedium],
                                NSForegroundColorAttributeName: NSColor.blackColor};
        [[NSString stringWithFormat:@"↑ %s", (const char *)up] drawAtPoint:NSMakePoint(40, 15) withAttributes:attrs];
        [[NSString stringWithFormat:@"↓ %s", (const char *)down] drawAtPoint:NSMakePoint(40, -3) withAttributes:attrs];
        [NSGraphicsContext restoreGraphicsState];
        NSData *png = [bitmap representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        if (png.length > capacity) return 0;
        [png getBytes:out length:png.length];
        return (int)png.length;
    }
}

// MyGo owns the menu and its action. Replace just the connection row while
// AppKit tracks the status menu, keeping the checkbox as a native fallback.
@interface RatashConnectionRow : NSView
@end

@implementation RatashConnectionRow
- (void)activate:(id)sender {
    NSMenuItem *item = self.enclosingMenuItem;
    if (!item.enabled) return;
    NSMenu *menu = item.menu;
    [menu cancelTracking];
    [menu performActionForItemAtIndex:[menu indexOfItem:item]];
}

- (void)mouseUp:(NSEvent *)event {
    if ([self mouse:[self convertPoint:event.locationInWindow fromView:nil] inRect:self.bounds])
        [self activate:self];
}

- (instancetype)initWithItem:(NSMenuItem *)item {
    self = [super initWithFrame:NSMakeRect(0, 0, 264, 46)];
    if (!self) return nil;
    // Align both labels with the menu text and keep the dot in the checkmark gutter.
    const CGFloat labelX = 22;
    NSTextField *title = [NSTextField labelWithString:item.title];
    title.font = [NSFont menuFontOfSize:0];
    title.frame = NSMakeRect(labelX, 22, 180, 19);
    [self addSubview:title];
    NSTextField *status = [NSTextField labelWithString:item.toolTip ?: @""];
    status.font = [NSFont systemFontOfSize:12];
    status.textColor = NSColor.secondaryLabelColor;
    status.frame = NSMakeRect(labelX, 5, 170, 16);
    [self addSubview:status];
    NSView *dot = [[NSView alloc] initWithFrame:NSMakeRect(labelX - 11, 9, 8, 8)];
    dot.wantsLayer = YES;
    dot.layer.cornerRadius = 4;
    dot.layer.backgroundColor = ([item.toolTip isEqual:@"Connected"] ? NSColor.systemGreenColor : NSColor.systemGrayColor).CGColor;
    [self addSubview:dot];
    NSSwitch *toggle = [NSSwitch new];
    [toggle sizeToFit];
    toggle.autoresizingMask = NSViewMinXMargin;
    [toggle setFrameOrigin:NSMakePoint(250 - toggle.frame.size.width, floor(23 - toggle.frame.size.height / 2))];
    toggle.enabled = item.enabled;
    toggle.state = item.state;
    toggle.accessibilityLabel = @"Ratash connection";
    toggle.target = self;
    toggle.action = @selector(activate:);
    [self addSubview:toggle];
    return self;
}
@end

uintptr_t ratash_watch_menu(void) {
    id token = [NSNotificationCenter.defaultCenter addObserverForName:NSMenuDidBeginTrackingNotification
        object:nil queue:nil usingBlock:^(NSNotification *note) {
            NSMenu *menu = note.object;
            NSMenuItem *item = menu.itemArray.firstObject;
            if (!menu.supermenu && [item.title isEqual:@"Ratash"] && item.toolTip && !item.view)
                item.view = [[RatashConnectionRow alloc] initWithItem:item];
        }];
    return (uintptr_t)CFBridgingRetain(token);
}

void ratash_unwatch_menu(uintptr_t token) {
    [NSNotificationCenter.defaultCenter removeObserver:CFBridgingRelease((void *)token)];
}
