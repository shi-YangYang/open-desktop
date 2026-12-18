#import <Foundation/Foundation.h>
#import <Security/Security.h>
#include <string.h>

// Namespace by signed app identifier as well as relay, so a development
// build never restores the release app's login on the same Mac.
static NSMutableDictionary *loginQuery(const char *key) {
    NSString *app = NSBundle.mainBundle.bundleIdentifier;
    if (!app.length) return nil;
    return [NSMutableDictionary dictionaryWithDictionary:@{
        (id)kSecClass: (id)kSecClassGenericPassword,
        (id)kSecAttrService: [app stringByAppendingString:@".login"],
        (id)kSecAttrAccount: [NSString stringWithUTF8String:key]
    }];
}

char *sparkReadLogin(const char *key) {
    @autoreleasepool {
        NSMutableDictionary *query = loginQuery(key);
        if (!query) return NULL;
        query[(id)kSecReturnData] = @YES;
        query[(id)kSecMatchLimit] = (id)kSecMatchLimitOne;
        CFTypeRef result = NULL;
        if (SecItemCopyMatching((CFDictionaryRef)query, &result) != errSecSuccess || !result) return NULL;
        NSData *data = (NSData *)result;
        BOOL devices = strncmp(key, "devices-", 8) == 0;
        BOOL valid = devices ? (data.length > 0 && data.length <= 8192) : data.length == 43;
        char *token = valid && !memchr(data.bytes, 0, data.length) ? strndup(data.bytes, data.length) : NULL;
        CFRelease(result);
        return token;
    }
}

void sparkWriteLogin(const char *key, const char *value) {
    @autoreleasepool {
        NSMutableDictionary *query = loginQuery(key);
        if (!query) return;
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
    }
}
