#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>

#include "webview_scrollbars_darwin.h"

@interface CDXWebViewEdgeCover : NSView
@end

@implementation CDXWebViewEdgeCover
- (NSView *)hitTest:(NSPoint)point {
    return nil;
}
@end

static NSString *const cdx_edge_cover_id = @"top.yujinping.cdx.webview-edge-cover";
static NSString *const cdx_loading_cover_id = @"top.yujinping.cdx.webview-loading-cover";

@interface CDXWebViewLoadingCover : NSView {
    NSProgressIndicator *_spinner;
    NSTextField *_label;
}
- (void)setBackground:(NSColor *)background;
- (void)setLoading:(BOOL)loading;
@end

@implementation CDXWebViewLoadingCover
- (instancetype)initWithFrame:(NSRect)frame {
    self = [super initWithFrame:frame];
    if (self == nil) return nil;
    self.wantsLayer = YES;
    self.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
    _spinner = [[NSProgressIndicator alloc] initWithFrame:NSZeroRect];
    _spinner.style = NSProgressIndicatorStyleSpinning;
    _spinner.controlSize = NSControlSizeSmall;
    _spinner.indeterminate = YES;
    _spinner.displayedWhenStopped = NO;
    [self addSubview:_spinner];
    _label = [NSTextField labelWithString:@"正在加载预览…"];
    _label.font = [NSFont systemFontOfSize:13.0];
    [self addSubview:_label];
    return self;
}
- (NSView *)hitTest:(NSPoint)point {
    return nil;
}
- (void)setBackground:(NSColor *)background {
    self.layer.backgroundColor = background.CGColor;
    CGFloat r = 0, g = 0, b = 0, a = 0;
    [[background colorUsingColorSpace:[NSColorSpace sRGBColorSpace]] getRed:&r green:&g blue:&b alpha:&a];
    _label.textColor = (r * 0.2126 + g * 0.7152 + b * 0.0722) > 0.55
        ? [NSColor colorWithWhite:0.45 alpha:1.0]
        : [NSColor colorWithWhite:0.80 alpha:1.0];
    [self setNeedsLayout:YES];
}
- (void)setLoading:(BOOL)loading {
    self.hidden = !loading;
    if (loading) {
        [_spinner startAnimation:nil];
    } else {
        [_spinner stopAnimation:nil];
    }
}
- (void)layout {
    [super layout];
    [_label sizeToFit];
    CGFloat gap = 8.0;
    CGFloat total = 16.0 + gap + NSWidth(_label.frame);
    CGFloat x = floor((NSWidth(self.bounds) - total) / 2.0);
    CGFloat y = floor((NSHeight(self.bounds) - 16.0) / 2.0);
    _spinner.frame = NSMakeRect(x, y, 16.0, 16.0);
    NSRect labelFrame = _label.frame;
    labelFrame.origin = NSMakePoint(x + 16.0 + gap,
                                    floor((NSHeight(self.bounds) - NSHeight(labelFrame)) / 2.0));
    _label.frame = labelFrame;
}
- (void)resizeSubviewsWithOldSize:(NSSize)oldSize {
    [self layout];
}
@end

static NSColor *cdx_rgb_color(unsigned int rgb) {
    return [NSColor colorWithSRGBRed:((rgb >> 16) & 0xff) / 255.0
                              green:((rgb >> 8) & 0xff) / 255.0
                               blue:(rgb & 0xff) / 255.0
                              alpha:1.0];
}

static void cdx_hide_scrollers(NSView *view) {
    if ([view isKindOfClass:[NSScrollView class]]) {
        NSScrollView *scroll = (NSScrollView *)view;
        scroll.drawsBackground = NO;
        scroll.hasVerticalScroller = NO;
        scroll.hasHorizontalScroller = NO;
        scroll.autohidesScrollers = YES;
    }
    for (NSView *child in view.subviews) {
        cdx_hide_scrollers(child);
    }
}

static void cdx_clip_webview_layer(NSView *web, NSColor *background) {
    web.wantsLayer = YES;
    web.clipsToBounds = YES;
    web.layer.masksToBounds = YES;
    web.layer.backgroundColor = background.CGColor;
    web.layer.opaque = YES;
}

static void cdx_tune_one_webview(WKWebView *web, NSColor *background, BOOL loading) {
    cdx_clip_webview_layer(web, background);
    web.underPageBackgroundColor = NSColor.clearColor;
    cdx_hide_scrollers(web);
    CDXWebViewLoadingCover *full = nil;
    CDXWebViewEdgeCover *edge = nil;
    for (NSView *child in web.subviews) {
        if ([child.identifier isEqualToString:cdx_edge_cover_id]) {
            edge = (CDXWebViewEdgeCover *)child;
        } else if ([child.identifier isEqualToString:cdx_loading_cover_id]) {
            full = (CDXWebViewLoadingCover *)child;
        }
    }
    if (full == nil) {
        full = [[CDXWebViewLoadingCover alloc] initWithFrame:NSZeroRect];
        full.identifier = cdx_loading_cover_id;
        [web addSubview:full positioned:NSWindowAbove relativeTo:nil];
    }
    full.frame = web.bounds;
    [full setBackground:background];
    [full setLoading:loading];
    [web addSubview:full positioned:NSWindowAbove relativeTo:nil];
    if (edge == nil) {
        edge = [[CDXWebViewEdgeCover alloc] initWithFrame:NSZeroRect];
        edge.identifier = cdx_edge_cover_id;
        edge.wantsLayer = YES;
        edge.autoresizingMask = NSViewMinXMargin | NSViewHeightSizable;
        [web addSubview:edge positioned:NSWindowAbove relativeTo:nil];
    }
    edge.frame = NSMakeRect(NSWidth(web.bounds) - 3.0, 0.0, 3.0, NSHeight(web.bounds));
    edge.layer.backgroundColor = background.CGColor;
    [web addSubview:edge positioned:NSWindowAbove relativeTo:nil];
}

static void cdx_tune_webviews(NSView *view, NSColor *background, BOOL loading) {
    if ([view isKindOfClass:[WKWebView class]]) {
        cdx_tune_one_webview((WKWebView *)view, background, loading);
    } else {
        for (NSView *child in view.subviews) {
            cdx_tune_webviews(child, background, loading);
        }
    }
}

static void cdx_apply_tune(unsigned int rgb, BOOL loading) {
    NSColor *background = cdx_rgb_color(rgb);
    for (NSWindow *window in NSApp.windows) {
        if (window.contentView != nil) {
            cdx_tune_webviews(window.contentView, background, loading);
        }
    }
}

void cdx_tune_markdown_webview(unsigned int rgb, int loading) {
    cdx_apply_tune(rgb, loading != 0);
    dispatch_async(dispatch_get_main_queue(), ^{
        cdx_apply_tune(rgb, loading != 0);
    });
}

void cdx_set_window_background(unsigned int rgb) {
    NSColor *background = cdx_rgb_color(rgb);
    for (NSWindow *window in NSApp.windows) {
        window.backgroundColor = background;
        NSView *content = window.contentView;
        if (content != nil) {
            content.wantsLayer = YES;
            content.layer.backgroundColor = background.CGColor;
            content.layer.opaque = YES;
        }
    }
}

static int cdx_probe_webview_clips(void) {
    NSView *view = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 120, 80)];
    cdx_clip_webview_layer(view, cdx_rgb_color(0x36363d));
    int clipped = view.clipsToBounds && view.layer.masksToBounds;
    [view release];
    return clipped;
}

int cdx_markdown_webview_clips_to_bounds(void) {
    return cdx_probe_webview_clips();
}
