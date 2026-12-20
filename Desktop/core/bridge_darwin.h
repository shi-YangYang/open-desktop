#pragma once
#include <stdint.h>

typedef void (*MacDispatch)(uintptr_t, const char *, const char *);
typedef struct { int direct; int bitrate; int wantsFrame; int keyframe; } DesktopBudget;

// Included by both cgo and Swift: signature mismatches fail the native build.
void SparkMacReply(uintptr_t, char *, char *);
void SparkMacStop(long long, long long);
DesktopBudget SparkMacBudget(uintptr_t);
int SparkMacWait(uintptr_t);
int SparkMacFrame(uintptr_t, char *, char *, char *, void *, int);
void SparkMacAudio(uint64_t, void *, int);
