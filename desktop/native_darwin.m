#import <Cocoa/Cocoa.h>
#import <LocalAuthentication/LocalAuthentication.h>
#include "_cgo_export.h"

@interface WifiholeService : NSObject
@end

@implementation WifiholeService
- (void)sendFiles:(NSPasteboard *)board userData:(NSString *)data error:(NSString **)error {
    NSArray *urls = [board readObjectsForClasses:@[ [NSURL class] ] options:@{NSPasteboardURLReadingFileURLsOnlyKey : @YES}];
    NSMutableArray *paths = [NSMutableArray array];
    for (NSURL *u in urls) {
        NSString *p = [[u filePathURL] path];
        if (p) [paths addObject:p];
    }
    NSData *json = [NSJSONSerialization dataWithJSONObject:paths options:0 error:nil];
    if (!json) return;
    NSString *s = [[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding];
    wifiholeFiles((char *)[s UTF8String]);
}
@end

void wifiholeServices(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp setServicesProvider:[[WifiholeService alloc] init]];
        NSUpdateDynamicServices();
        // Without this macOS slows a hidden app down so much that other devices lose sight of it.
        static id<NSObject> listening;
        if (!listening) listening = [[[NSProcessInfo processInfo] beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep reason:@"Ready to receive files"] retain];
    });
}

void wifiholeStayAwake(int on) {
    dispatch_async(dispatch_get_main_queue(), ^{
        static id<NSObject> moving;
        if (on && !moving) {
            moving = [[[NSProcessInfo processInfo] beginActivityWithOptions:NSActivityUserInitiated | NSActivityIdleSystemSleepDisabled reason:@"Moving files"] retain];
        } else if (!on && moving) {
            [[NSProcessInfo processInfo] endActivity:moving];
            [moving release];
            moving = nil;
        }
    });
}

void wifiholeAttention(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [NSApp requestUserAttention:NSInformationalRequest];
    });
}

void wifiholeChime(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSSound *s = [NSSound soundNamed:@"Glass"];
        [s setVolume:0.35];
        [s play];
    });
}

static void onMain(void (^f)(void)) {
    if ([NSThread isMainThread]) f(); else dispatch_sync(dispatch_get_main_queue(), f);
}

// The caller frees what these two return.
char *wifiholeCopiedFiles(void) {
    __block char *out = NULL;
    onMain(^{
        NSArray *urls = [[NSPasteboard generalPasteboard] readObjectsForClasses:@[ [NSURL class] ] options:@{NSPasteboardURLReadingFileURLsOnlyKey : @YES}];
        NSMutableArray *paths = [NSMutableArray array];
        for (NSURL *u in urls) {
            NSString *p = [[u filePathURL] path];
            if (p) [paths addObject:p];
        }
        NSData *json = [NSJSONSerialization dataWithJSONObject:paths options:0 error:nil];
        if (![paths count] || !json) return;
        out = calloc([json length] + 1, 1);
        if (out) memcpy(out, [json bytes], [json length]);
    });
    return out;
}

void *wifiholeCopiedPicture(int *n) {
    __block void *out = NULL;
    onMain(^{
        NSPasteboard *b = [NSPasteboard generalPasteboard];
        NSData *png = [b dataForType:NSPasteboardTypePNG];
        if (!png) {
            NSData *tiff = [b dataForType:NSPasteboardTypeTIFF];
            if (tiff) png = [[NSBitmapImageRep imageRepWithData:tiff] representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
        }
        if (![png length] || [png length] > 200000000) return;
        out = malloc([png length]);
        if (!out) return;
        memcpy(out, [png bytes], [png length]);
        *n = (int)[png length];
    });
    return out;
}

// 1: it is the owner, 0: it isn't, or they changed their mind, 2: there is nothing to ask for.
// Not to be called on the main thread.
int wifiholeProve(const char *why) {
    LAContext *c = [[LAContext alloc] init];
    NSString *text = [NSString stringWithUTF8String:why];
    if (![c canEvaluatePolicy:LAPolicyDeviceOwnerAuthentication error:nil]) { [c release]; return 2; }
    dispatch_semaphore_t done = dispatch_semaphore_create(0);
    __block int answer = 0;
    [c evaluatePolicy:LAPolicyDeviceOwnerAuthentication localizedReason:text reply:^(BOOL ok, NSError *e) {
        answer = ok ? 1 : 0;
        dispatch_semaphore_signal(done);
    }];
    dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
    dispatch_release(done);
    [c release];
    return answer;
}
