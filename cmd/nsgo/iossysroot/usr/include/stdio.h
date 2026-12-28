// What Go takes from <stdio.h> on iOS; see iossysroot.go.
#pragma once

#include <stdarg.h>

typedef struct __sFILE FILE;

extern FILE *__stderrp;
#define stderr __stderrp

int fprintf(FILE *, const char *, ...);
int vfprintf(FILE *, const char *, va_list);
