#import <Foundation/Foundation.h>
#import <Security/Security.h>
#import <TargetConditionals.h>
#if !TARGET_OS_OSX
#import <LocalAuthentication/LocalAuthentication.h>
#endif
#include <string.h>

// Login, host identity and device bindings all use this path. A locked vault
// or a changed app signature must not open a password dialog in the background.
static void withLoginItem(const char *key, void (^use)(NSMutableDictionary *)) {
    @autoreleasepool {
        NSString *app = NSBundle.mainBundle.bundleIdentifier;
        if (!app.length) return;
        NSMutableDictionary *query = [NSMutableDictionary dictionaryWithDictionary:@{
            (id)kSecClass: (id)kSecClassGenericPassword,
            (id)kSecAttrService: [app stringByAppendingString:@".login"],
            (id)kSecAttrAccount: [NSString stringWithUTF8String:key]
        }];
#if TARGET_OS_OSX
        // The desktop distribution uses the file-based login keychain. Its
        // ACL prompts are not controlled by LAContext. Scope the legacy flag
        // to one synchronous operation and preserve the caller's setting.
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
        @synchronized (@"app.opendesktop.login.access") {
            Boolean previous;
            if (SecKeychainGetUserInteractionAllowed(&previous) != errSecSuccess ||
                SecKeychainSetUserInteractionAllowed(false) != errSecSuccess) return;
            @try {
                use(query);
            } @finally {
                SecKeychainSetUserInteractionAllowed(previous);
            }
        }
#pragma clang diagnostic pop
#else
        LAContext *context = [[[LAContext alloc] init] autorelease];
        context.interactionNotAllowed = YES;
        query[(id)kSecUseAuthenticationContext] = context;
        use(query);
#endif
    }
}

char *sparkReadLogin(const char *key) {
    __block char *token = NULL;
    withLoginItem(key, ^(NSMutableDictionary *query) {
        query[(id)kSecReturnData] = @YES;
        query[(id)kSecMatchLimit] = (id)kSecMatchLimitOne;
        CFTypeRef result = NULL;
        if (SecItemCopyMatching((CFDictionaryRef)query, &result) != errSecSuccess || !result) return;
        NSData *data = (NSData *)result;
        BOOL devices = strncmp(key, "devices-", 8) == 0;
        BOOL valid = devices ? (data.length > 0 && data.length <= 8192) : data.length == 43;
        if (valid && !memchr(data.bytes, 0, data.length)) token = strndup(data.bytes, data.length);
        CFRelease(result);
    });
    return token;
}

void sparkWriteLogin(const char *key, const char *value) {
    withLoginItem(key, ^(NSMutableDictionary *query) {
        if (!value[0]) {
            SecItemDelete((CFDictionaryRef)query);
            return;
        }
        NSData *data = [NSData dataWithBytes:value length:strlen(value)];
        NSDictionary *changes = @{(id)kSecValueData: data};
        if (SecItemUpdate((CFDictionaryRef)query, (CFDictionaryRef)changes) == errSecItemNotFound) {
            query[(id)kSecValueData] = data;
#if TARGET_OS_IPHONE
            query[(id)kSecAttrAccessible] = (id)kSecAttrAccessibleWhenUnlockedThisDeviceOnly;
#endif
            SecItemAdd((CFDictionaryRef)query, NULL);
        }
    });
}
