// What Go takes from <stdlib.h> on iOS; see iossysroot.go.
#pragma once

#include <stddef.h>

__attribute__((noreturn)) void abort(void);
void *malloc(size_t);
void free(void *);
int setenv(const char *, const char *, int);
int unsetenv(const char *);
