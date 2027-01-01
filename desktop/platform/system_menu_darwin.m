#import <AppKit/AppKit.h>

#include "system_menu_darwin.h"

static BOOL cdx_has_action(NSMenu *menu, SEL action) {
    for (NSMenuItem *item in menu.itemArray) {
        if (item.action == action) {
            return YES;
        }
    }
    return NO;
}

static void cdx_set_title_for_action(NSMenu *menu, SEL action, NSString *title) {
    for (NSMenuItem *item in menu.itemArray) {
        if (item.action == action) {
            item.title = title;
        }
    }
}

void cdx_localize_menu_bar(void *menu_bar) {
    NSMenu *bar = (NSMenu *)menu_bar;
    if (bar == nil || bar.itemArray.count == 0) {
        return;
    }

    NSMenu *application_menu = bar.itemArray[0].submenu;
    if (application_menu != nil) {
        cdx_set_title_for_action(application_menu, @selector(hide:), @"隐藏 CDX");
        cdx_set_title_for_action(application_menu, @selector(hideOtherApplications:), @"隐藏其他");
        cdx_set_title_for_action(application_menu, @selector(unhideAllApplications:), @"全部显示");
        cdx_set_title_for_action(application_menu, @selector(terminate:), @"退出 CDX");
    }

    for (NSMenuItem *top_item in bar.itemArray) {
        NSMenu *window_menu = top_item.submenu;
        if (window_menu == application_menu ||
            !cdx_has_action(window_menu, @selector(performMiniaturize:)) ||
            !cdx_has_action(window_menu, @selector(performZoom:))) {
            continue;
        }
        top_item.title = @"窗口";
        window_menu.title = @"窗口";
        cdx_set_title_for_action(window_menu, @selector(performMiniaturize:), @"最小化");
        cdx_set_title_for_action(window_menu, @selector(performZoom:), @"缩放");
        cdx_set_title_for_action(window_menu, @selector(toggleFullScreen:), @"切换全屏幕");
        cdx_set_title_for_action(window_menu, @selector(arrangeInFront:), @"前置全部窗口");
        break;
    }
}

void cdx_localize_current_system_menu(void) {
    cdx_localize_menu_bar(NSApp.mainMenu);
}
