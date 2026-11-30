#ifndef SIMPLEBASE_APPLEVM_VMM_H
#define SIMPLEBASE_APPLEVM_VMM_H

#include <stdint.h>

typedef struct sbvm sbvm;

typedef struct {
    const char *tag;
    const char *path;
} sbvm_share;

typedef struct {
    int cpus;
    uint64_t memory_bytes;
    const char *kernel;
    const char *initrd;
    const char *rootfs;
    const char *disk;
    const char *cmdline;
    const char *console;
    uint32_t agent_port;
    const sbvm_share *shares;
    int share_count;
    int rosetta;
} sbvm_config;

enum {
    SBVM_EVENT_CONNECTED = 1,
    SBVM_EVENT_STOPPED = 2,
};

typedef struct {
    int kind;
    int fd;
    void *connection;
    char *error;
} sbvm_event;

int sbvm_check_virtualization(char **error);
sbvm *sbvm_start(const sbvm_config *config, char **error);
int sbvm_next_event(sbvm *vm, int timeout_ms, sbvm_event *event);
void sbvm_event_dispose(sbvm_event *event);
int sbvm_stop(sbvm *vm, char **error);
int sbvm_is_running(sbvm *vm);
void sbvm_connection_release(sbvm *vm, void *connection);
void sbvm_free(sbvm *vm);
void sbvm_string_free(char *s);

#endif
