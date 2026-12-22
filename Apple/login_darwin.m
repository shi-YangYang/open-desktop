#import <Foundation/Foundation.h>
#import <Security/Security.h>
#import <TargetConditionals.h>
#if !TARGET_OS_OSX
#import <LocalAuthentication/LocalAuthentication.h>
#endif
#include <string.h>

#if TARGET_OS_OSX
// Updating a file-keychain item can succeed even if the new binary cannot
// read it. Keep each ad hoc build's credentials in its own ACL-protected
// account. A signed release from the same team can keep its account on update.
static NSString *loginScope(void) {
    static NSString *scope;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        SecCodeRef code = NULL;
        if (SecCodeCopySelf(kSecCSDefaultFlags, &code) != errSecSuccess) return;
        CFDictionaryRef details = NULL;
        OSStatus status = SecCodeCopySigningInformation(code, kSecCSDefaultFlags, &details);
        CFRelease(code);
        if (status != errSecSuccess || !details) return;
        NSDictionary *info = (NSDictionary *)details;
        NSString *team = info[(id)kSecCodeInfoTeamIdentifier];
        NSData *hash = info[(id)kSecCodeInfoUnique];
        scope = [(team.length ? team : [hash base64EncodedStringWithOptions:0]) copy];
        CFRelease(details);
    });
    return scope;
}
#endif

// Login, host identity and device bindings all use this path. A locked vault
// or a changed app signature must not open a password dialog in the background.
static void withLoginItem(const char *key, void (^use)(NSMutableDictionary *)) {
    @autoreleasepool {
        NSString *app = NSBundle.mainBundle.bundleIdentifier;
        if (!app.length) return;
        NSString *account = [NSString stringWithUTF8String:key];
#if TARGET_OS_OSX
        NSString *scope = loginScope();
        if (!scope.length) return;
        account = [NSString stringWithFormat:@"%@.%@", account, scope];
#endif
        NSMutableDictionary *query = [NSMutableDictionary dictionaryWithDictionary:@{
            (id)kSecClass: (id)kSecClassGenericPassword,
            (id)kSecAttrService: [app stringByAppendingString:@".login"],
            (id)kSecAttrAccount: account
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
        BOOL record = strncmp(key, "devices-", 8) == 0 || strncmp(key, "share-", 6) == 0;
        BOOL valid = record ? (data.length > 0 && data.length <= 8192) : data.length == 43;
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
