//go:build darwin && cgo && !vivahead

#import <AppKit/AppKit.h>
#include <string.h>

// An empty string indicates cancellation. JSON preserves spaces, newlines and
// non-ASCII filenames in a multi-selection. The Go caller owns the result.
static char *runConfigPanel(NSOpenPanel *panel, const char *title, BOOL folder, BOOL multiple) {
    panel.title = [NSString stringWithUTF8String:title];
    panel.canChooseDirectories = folder;
    panel.canChooseFiles = !folder;
    panel.allowsMultipleSelection = multiple;
    panel.showsHiddenFiles = YES;

    NSWindow *previous = NSApp.keyWindow;
    NSModalResponse response = [panel runModal];
    if (previous.visible) [previous makeKeyAndOrderFront:nil];
    if (response == NSModalResponseCancel) return strdup("");
    if (response != NSModalResponseOK) return NULL;

    NSMutableArray *paths = [NSMutableArray array];
    for (NSURL *url in panel.URLs) {
        if (!url.isFileURL || !url.path.length) return NULL;
        [paths addObject:url.path];
    }
    NSData *data = [NSJSONSerialization dataWithJSONObject:paths options:0 error:NULL];
    if (!data) return NULL;
    return strndup(data.bytes, data.length);
}

char *pshellPickConfig(const char *title, bool directory, bool multiple) {
    __block char *result = NULL;
    void (^run)(void) = ^{
        @autoreleasepool {
            result = runConfigPanel([NSOpenPanel openPanel], title, directory, multiple);
        }
    };
    if (NSThread.isMainThread) run();
    else dispatch_sync(dispatch_get_main_queue(), run);
    return result;
}
