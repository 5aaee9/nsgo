// What Go takes from <signal.h> on iOS; see iossysroot.go.
#pragma once

typedef unsigned int sigset_t;

#define SIG_SETMASK 3

#define sigfillset(set) (*(set) = ~(sigset_t)0, 0)

int pthread_sigmask(int, const sigset_t *, sigset_t *);
