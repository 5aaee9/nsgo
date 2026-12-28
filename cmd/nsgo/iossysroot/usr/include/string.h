// What Go takes from <string.h> on iOS; see iossysroot.go.
#pragma once

#include <stddef.h>

char *strerror(int);
