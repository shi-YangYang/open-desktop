#import <Foundation/Foundation.h>
#import <React/RCTBridgeModule.h>
#import <SparkMobileSpec/SparkMobileSpec.h>

// The SwiftUI host owns its account and all private transports. Only the
// presentation snapshot goes to JS, never a login ticket, frame or file body.
@interface SparkMobile : NativeSparkMobileSpecBase <NativeSparkMobileSpec>
@end

@implementation SparkMobile
RCT_EXPORT_MODULE(SparkMobile)

+ (BOOL)requiresMainQueueSetup { return NO; }

- (instancetype)init {
    if ((self = [super init])) {
        [[NSNotificationCenter defaultCenter] addObserver:self
            selector:@selector(publish:) name:@"SparkMobileSnapshot" object:nil];
    }
    return self;
}

- (void)publish:(NSNotification *)notification {
    [self emitOnState:notification.object];
}

- (void)dispatch:(NSString *)action data:(NSString *)data {
    dispatch_async(dispatch_get_main_queue(), ^{
        [[NSNotificationCenter defaultCenter] postNotificationName:@"SparkMobileCommand"
            object:action userInfo:@{@"data": data}];
    });
}

- (std::shared_ptr<facebook::react::TurboModule>)getTurboModule:
    (const facebook::react::ObjCTurboModule::InitParams &)params {
    return std::make_shared<facebook::react::NativeSparkMobileSpecJSI>(params);
}
@end
