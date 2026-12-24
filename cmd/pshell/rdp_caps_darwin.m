//go:build darwin && cgo && !vivahead

#import <AppKit/AppKit.h>
#import <GameController/GameController.h>

extern void pshellCapsLockPressed(void);

// Observe only the physical Caps Lock button. AppKit flagsChanged may track
// the latched state instead of a tap when Caps Lock switches input sources.
static id capsConnectObserver;
static NSUInteger capsGeneration;
static NSInteger capsWindowNumber;

static void bindCapsButton(void) API_AVAILABLE(macos(11.0)) {
    GCKeyboard *keyboard = GCKeyboard.coalescedKeyboard;
    GCControllerButtonInput *button = [keyboard.keyboardInput buttonForKeyCode:GCKeyCodeCapsLock];
    if (!button) return;
    // GCDevice delivers button changes on the main queue by default.
    NSUInteger generation = ++capsGeneration;
    button.pressedChangedHandler = ^(GCControllerButtonInput *input, float value, BOOL pressed) {
        (void)input;
        (void)value;
        if (!pressed || generation != capsGeneration || !NSApp.active ||
            !NSApp.keyWindow || NSApp.keyWindow.windowNumber != capsWindowNumber ||
            NSApp.modalWindow || NSApp.keyWindow.attachedSheet) return;
        NSEventModifierFlags chord = NSEventModifierFlagCommand | NSEventModifierFlagControl |
                                     NSEventModifierFlagOption | NSEventModifierFlagShift;
        if (!(NSEvent.modifierFlags & chord)) pshellCapsLockPressed();
    };
}

void pshellWatchCapsLock(int enabled) {
    if (@available(macOS 11.0, *)) {
        ++capsGeneration;
        NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
        if (capsConnectObserver) {
            [center removeObserver:capsConnectObserver];
            capsConnectObserver = nil;
            [GCKeyboard.coalescedKeyboard.keyboardInput buttonForKeyCode:GCKeyCodeCapsLock].pressedChangedHandler = nil;
        }
        if (!enabled || !NSApp.keyWindow) return;
        capsWindowNumber = NSApp.keyWindow.windowNumber;
        capsConnectObserver = [center addObserverForName:GCKeyboardDidConnectNotification
            object:nil queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *note) {
                (void)note;
                if (capsConnectObserver) bindCapsButton();
            }];
        bindCapsButton();
    }
}
