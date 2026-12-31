#import <Cocoa/Cocoa.h>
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
