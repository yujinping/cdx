#import <AppKit/AppKit.h>

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

extern void cdx_localize_menu_bar(void *menuBar);

static void appendMenuItem(NSMutableString *out, char *line, NSMenuItem *item, BOOL includeState) {
    NSString *key = item.keyEquivalent.length > 0 ? item.keyEquivalent : @" ";
    NSEventModifierFlags flags = item.keyEquivalentModifierMask;
    if (includeState) {
        [out appendFormat:@"%@|%@|%@|%@|cmd=%d|option=%d|shift=%d|control=%d|enabled=%ld|state=%ld|tag=%ld\n",
         @(line), item.title, NSStringFromSelector(item.action), key,
         !!(flags & NSEventModifierFlagCommand),
         !!(flags & NSEventModifierFlagOption),
         !!(flags & NSEventModifierFlagShift),
         !!(flags & NSEventModifierFlagControl), (long)item.enabled,
         (long)item.state, (long)item.tag];
    } else {
        [out appendFormat:@"%@|%@\n", @(line), item.title];
    }
}

static NSMenuItem *item(NSMenu *menu, NSString *title, SEL action, NSString *key,
                        NSEventModifierFlags flags, NSInteger tag) {
    NSMenuItem *item = [[[NSMenuItem alloc] initWithTitle:title action:action keyEquivalent:key] autorelease];
    item.keyEquivalentModifierMask = flags;
    item.tag = tag;
    [menu addItem:item];
    return item;
}

static NSMenuItem *topLevel(NSMenu *bar, NSString *title, NSMenu *submenu) {
    NSMenuItem *item = [[[NSMenuItem alloc] initWithTitle:title action:nil keyEquivalent:@""] autorelease];
    item.submenu = submenu;
    [bar addItem:item];
    return item;
}

char *cdxTestLocalizedSystemMenuSnapshot(void) {
    @autoreleasepool {
        NSMenu *bar = [[NSMenu alloc] init];

        NSMenu *app = [[NSMenu alloc] init];
        item(app, @"Hide CDX", @selector(hide:), @"h", NSEventModifierFlagCommand, 101);
        item(app, @"Hide Others", @selector(hideOtherApplications:), @"h",
             NSEventModifierFlagCommand | NSEventModifierFlagOption, 102);
        NSMenuItem *showAll = item(app, @"Show All", @selector(unhideAllApplications:), @"", 0, 103);
        showAll.enabled = NO;
        showAll.state = NSControlStateValueOn;
        [app addItem:[NSMenuItem separatorItem]];
        item(app, @"Quit CDX", @selector(terminate:), @"q", NSEventModifierFlagCommand, 104);
        NSMenuItem *keptApp = item(app, @"保留动作", @selector(keepAction:), @"x",
                                   NSEventModifierFlagOption | NSEventModifierFlagShift, 105);
        keptApp.enabled = NO;
        keptApp.state = NSControlStateValueOn;
        NSMenuItem *appParent = topLevel(bar, @"CDX", app);

        NSMenu *window = [[NSMenu alloc] initWithTitle:@"Window"];
        item(window, @"Minimize", @selector(performMiniaturize:), @"m", NSEventModifierFlagCommand, 201);
        item(window, @"Zoom", @selector(performZoom:), @"", 0, 202);
        item(window, @"Toggle Full Screen", @selector(toggleFullScreen:), @"f",
             NSEventModifierFlagCommand | NSEventModifierFlagControl, 203);
        [window addItem:[NSMenuItem separatorItem]];
        item(window, @"Bring All to Front", @selector(arrangeInFront:), @"", 0, 206);
        [window addItem:[NSMenuItem separatorItem]];
        item(window, @"其他项目", @selector(keepWindowAction:), @"w",
             NSEventModifierFlagShift | NSEventModifierFlagControl, 204);
        item(window, @"项目 A", @selector(makeKeyAndOrderFront:), @"", 0, 205);
        NSMenuItem *windowParent = topLevel(bar, @"Window", window);

        NSMenu *file = [[NSMenu alloc] initWithTitle:@"文件"];
        item(file, @"保留动作", @selector(terminate:), @"t", NSEventModifierFlagCommand, 301);
        topLevel(bar, @"文件", file);

        cdx_localize_menu_bar(bar);
        cdx_localize_menu_bar(bar);

        NSMutableString *out = [[NSMutableString alloc] init];
        appendMenuItem(out, "app-parent", appParent, NO);
        appendMenuItem(out, "app-item", app.itemArray[0], YES);
        appendMenuItem(out, "app-item", app.itemArray[1], YES);
        appendMenuItem(out, "app-item", app.itemArray[2], YES);
        appendMenuItem(out, "app-item", app.itemArray[4], YES);
        appendMenuItem(out, "app-nontarget", keptApp, YES);
        appendMenuItem(out, "window-parent", windowParent, NO);
        NSMenuItem *windowTitle = [[[NSMenuItem alloc] initWithTitle:window.title action:nil keyEquivalent:@""] autorelease];
        appendMenuItem(out, "window-sub", windowTitle, NO);
        appendMenuItem(out, "window-item", window.itemArray[0], YES);
        appendMenuItem(out, "window-item", window.itemArray[1], YES);
        appendMenuItem(out, "window-item", window.itemArray[2], YES);
        appendMenuItem(out, "window-item", window.itemArray[4], YES);
        appendMenuItem(out, "window-nontarget", window.itemArray[6], YES);
        appendMenuItem(out, "window-dynamic", window.itemArray[7], YES);
        appendMenuItem(out, "file-parent", bar.itemArray[2], NO);
        appendMenuItem(out, "file-item", file.itemArray[0], YES);

        return strdup(out.UTF8String);
    }
}
