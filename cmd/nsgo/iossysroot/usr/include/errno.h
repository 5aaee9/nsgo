// What Go takes from <errno.h> on iOS; see iossysroot.go.
#pragma once

int *__error(void);
#define errno (*__error())

#define EAGAIN 35
