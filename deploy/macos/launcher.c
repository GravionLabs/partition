// The main program of Partition Worker.app. macOS gives the Local Network
// permission to an app, not to a bare binary started by launchd, and a child
// counts as part of the app. It runs its arguments as a child, hands on the
// signals to stop and ends with the status of the child.
#include <errno.h>
#include <signal.h>
#include <spawn.h>
#include <stdio.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

extern char **environ;
static volatile sig_atomic_t child;

static void forward(int sig) {
  int saved = errno;
  if (child > 0) kill((pid_t)child, sig);
  errno = saved;
}

int main(int argc, char **argv) {
  if (argc < 2) {
    fprintf(stderr, "usage: partition-worker <program> [<argument>...]\n");
    return 64;
  }
  // Blocked until the child is known, so that no signal is lost.
  sigset_t stop, before;
  sigemptyset(&stop);
  sigaddset(&stop, SIGTERM);
  sigaddset(&stop, SIGINT);
  sigaddset(&stop, SIGHUP);
  sigprocmask(SIG_BLOCK, &stop, &before);
  struct sigaction action;
  memset(&action, 0, sizeof action);
  action.sa_handler = forward;
  sigaction(SIGTERM, &action, NULL);
  sigaction(SIGINT, &action, NULL);
  sigaction(SIGHUP, &action, NULL);

  posix_spawnattr_t attributes;
  posix_spawnattr_init(&attributes);
  posix_spawnattr_setsigmask(&attributes, &before);
  // A group of its own: launchd signals the whole group of the launcher, and a
  // second signal would make the worker end its sessions at once.
  posix_spawnattr_setpgroup(&attributes, 0);
  posix_spawnattr_setflags(&attributes, POSIX_SPAWN_SETSIGMASK | POSIX_SPAWN_SETPGROUP);
  pid_t pid;
  int failed = posix_spawn(&pid, argv[1], NULL, &attributes, argv + 1, environ);
  if (failed) {
    fprintf(stderr, "partition-worker: %s: %s\n", argv[1], strerror(failed));
    return 71;
  }
  child = pid;
  sigprocmask(SIG_SETMASK, &before, NULL);

  int status;
  while (waitpid(pid, &status, 0) < 0)
    if (errno != EINTR) return 71;
  return WIFEXITED(status) ? WEXITSTATUS(status) : 128 + WTERMSIG(status);
}
