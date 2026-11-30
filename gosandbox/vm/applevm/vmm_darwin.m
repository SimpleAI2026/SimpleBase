// Virtualization.framework 桥。所有 VZ 对象都只在 sbvm.queue 上创建、访问与释放。
#import <Virtualization/Virtualization.h>
#import <Foundation/Foundation.h>
#import <Security/Security.h>
#import <CoreFoundation/CoreFoundation.h>
#import <dispatch/dispatch.h>
#import <fcntl.h>
#import <pthread.h>
#import <stdlib.h>
#import <string.h>
#import <unistd.h>

#include "vmm_darwin.h"

typedef struct sbvm_event_node {
    sbvm_event event;
    struct sbvm_event_node *next;
} sbvm_event_node;

struct sbvm {
    dispatch_queue_t queue;
    VZVirtualMachine *machine;
    id machine_delegate;
    VZVirtioSocketListener *listener;
    id listener_delegate;
    void *active_connection;
    pthread_mutex_t mutex;
    pthread_cond_t cond;
    sbvm_event_node *head;
    sbvm_event_node *tail;
};

static void sbvm_set_error(char **out, const char *message) {
    if (out != NULL && *out == NULL) {
        *out = strdup(message);
    }
}

static void sbvm_set_nserror(char **out, const char *operation, NSError *error) {
    if (out == NULL || *out != NULL) {
        return;
    }
    const char *description = error.localizedDescription.UTF8String;
    if (description == NULL) {
        description = "unknown Virtualization.framework error";
    }
    char *message = NULL;
    if (asprintf(&message, "%s: %s", operation, description) >= 0) {
        *out = message;
    }
}

static char *sbvm_nserror_string(NSError *error) {
    const char *description = error.localizedDescription.UTF8String;
    return strdup(description == NULL ? "virtual machine stopped with an unknown error" : description);
}

static void sbvm_push(sbvm *vm, int kind, int fd, void *connection, NSError *error) {
    sbvm_event_node *node = calloc(1, sizeof(*node));
    if (node == NULL) {
        if (fd >= 0) {
            close(fd);
        }
        return;
    }
    node->event.kind = kind;
    node->event.fd = fd;
    node->event.connection = connection;
    if (error != NULL) {
        node->event.error = sbvm_nserror_string(error);
    }
    pthread_mutex_lock(&vm->mutex);
    if (vm->tail == NULL) {
        vm->head = node;
    } else {
        vm->tail->next = node;
    }
    vm->tail = node;
    pthread_cond_signal(&vm->cond);
    pthread_mutex_unlock(&vm->mutex);
}

@interface SBSandboxMachineDelegate : NSObject <VZVirtualMachineDelegate>
- (instancetype)initWithVMM:(sbvm *)vm;
@end

@implementation SBSandboxMachineDelegate {
    sbvm *_vm;
}
- (instancetype)initWithVMM:(sbvm *)vm {
    self = [super init];
    if (self != nil) {
        _vm = vm;
    }
    return self;
}
- (void)guestDidStopVirtualMachine:(VZVirtualMachine *)machine {
    (void)machine;
    sbvm_push(_vm, SBVM_EVENT_STOPPED, -1, NULL, NULL);
}
- (void)virtualMachine:(VZVirtualMachine *)machine didStopWithError:(NSError *)error {
    (void)machine;
    sbvm_push(_vm, SBVM_EVENT_STOPPED, -1, NULL, error);
}
@end

@interface SBSandboxSocketDelegate : NSObject <VZVirtioSocketListenerDelegate>
- (instancetype)initWithVMM:(sbvm *)vm;
@end

@implementation SBSandboxSocketDelegate {
    sbvm *_vm;
}
- (instancetype)initWithVMM:(sbvm *)vm {
    self = [super init];
    if (self != nil) {
        _vm = vm;
    }
    return self;
}
- (BOOL)listener:(VZVirtioSocketListener *)listener
    shouldAcceptNewConnection:(VZVirtioSocketConnection *)connection
             fromSocketDevice:(VZVirtioSocketDevice *)device {
    (void)listener;
    (void)device;
    if (_vm->active_connection != NULL) {
        return NO;
    }
    int fd = dup(connection.fileDescriptor);
    if (fd < 0) {
        return NO;
    }
    _vm->active_connection = [connection retain];
    sbvm_push(_vm, SBVM_EVENT_CONNECTED, fd, _vm->active_connection, NULL);
    return YES;
}
@end

int sbvm_check_virtualization(char **error) {
    if (![VZVirtualMachine isSupported]) {
        sbvm_set_error(error, "Virtualization.framework is not supported on this Mac");
        return -1;
    }
    SecTaskRef task = SecTaskCreateFromSelf(NULL);
    if (task == NULL) {
        sbvm_set_error(error, "cannot inspect the current process code-signing entitlements");
        return -1;
    }
    CFTypeRef value = SecTaskCopyValueForEntitlement(task, CFSTR("com.apple.security.virtualization"), NULL);
    CFRelease(task);
    int allowed = value != NULL && CFGetTypeID(value) == CFBooleanGetTypeID() && CFBooleanGetValue((CFBooleanRef)value);
    if (value != NULL) {
        CFRelease(value);
    }
    if (!allowed) {
        sbvm_set_error(error, "missing com.apple.security.virtualization entitlement");
        return -1;
    }
    return 0;
}

static NSURL *sbvm_url(const char *path) {
    NSString *value = [NSString stringWithUTF8String:path];
    return [NSURL fileURLWithPath:value isDirectory:NO];
}

static VZDiskImageStorageDeviceAttachment *sbvm_disk(const char *path, BOOL read_only, NSError **error) {
    return [[VZDiskImageStorageDeviceAttachment alloc]
        initWithURL:sbvm_url(path)
           readOnly:read_only
              error:error];
}

sbvm *sbvm_start(const sbvm_config *config, char **error) {
    sbvm *vm = calloc(1, sizeof(*vm));
    if (vm == NULL) {
        sbvm_set_error(error, "out of memory");
        return NULL;
    }
    pthread_mutex_init(&vm->mutex, NULL);
    pthread_cond_init(&vm->cond, NULL);
    vm->queue = dispatch_queue_create("dev.simplebase.applevm", DISPATCH_QUEUE_SERIAL);

    dispatch_sync(vm->queue, ^{
        @autoreleasepool {
            NSError *validation = nil;
            VZLinuxBootLoader *boot = [[VZLinuxBootLoader alloc]
                initWithKernelURL:sbvm_url(config->kernel)];
            boot.initialRamdiskURL = sbvm_url(config->initrd);
            boot.commandLine = [NSString stringWithUTF8String:config->cmdline];

            VZVirtualMachineConfiguration *configuration = [[VZVirtualMachineConfiguration alloc] init];
            configuration.bootLoader = boot;
            configuration.platform = [[VZGenericPlatformConfiguration alloc] init];
            configuration.CPUCount = (NSUInteger)config->cpus;
            configuration.memorySize = config->memory_bytes;

            VZDiskImageStorageDeviceAttachment *root = sbvm_disk(config->rootfs, YES, &validation);
            if (root == nil) {
                sbvm_set_nserror(error, "open root filesystem", validation);
                [configuration release];
                [boot release];
                return;
            }
            VZDiskImageStorageDeviceAttachment *disk = sbvm_disk(config->disk, NO, &validation);
            if (disk == nil) {
                sbvm_set_nserror(error, "open writable disk", validation);
                [root release];
                [configuration release];
                [boot release];
                return;
            }
            VZVirtioBlockDeviceConfiguration *root_device = [[VZVirtioBlockDeviceConfiguration alloc] initWithAttachment:root];
            VZVirtioBlockDeviceConfiguration *disk_device = [[VZVirtioBlockDeviceConfiguration alloc] initWithAttachment:disk];
            configuration.storageDevices = @[root_device, disk_device];
            [root_device release];
            [disk_device release];
            [root release];
            [disk release];

            if (config->console != NULL) {
                int fd = open(config->console, O_CREAT | O_WRONLY | O_APPEND, 0600);
                if (fd < 0) {
                    sbvm_set_error(error, "open console log");
                    [configuration release];
                    [boot release];
                    return;
                }
                NSFileHandle *handle = [[NSFileHandle alloc] initWithFileDescriptor:fd closeOnDealloc:YES];
                VZFileHandleSerialPortAttachment *attachment = [[VZFileHandleSerialPortAttachment alloc]
                    initWithFileHandleForReading:nil fileHandleForWriting:handle];
                VZVirtioConsoleDeviceSerialPortConfiguration *serial = [[VZVirtioConsoleDeviceSerialPortConfiguration alloc] init];
                serial.attachment = attachment;
                configuration.serialPorts = @[serial];
                [serial release];
                [attachment release];
                [handle release];
            }

            configuration.socketDevices = @[[[VZVirtioSocketDeviceConfiguration alloc] init]];
            configuration.entropyDevices = @[[[VZVirtioEntropyDeviceConfiguration alloc] init]];
            configuration.memoryBalloonDevices = @[[[VZVirtioTraditionalMemoryBalloonDeviceConfiguration alloc] init]];

            NSMutableArray *shares = [[NSMutableArray alloc] init];
            for (int i = 0; i < config->share_count; i++) {
                NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:config->shares[i].path] isDirectory:YES];
                VZSharedDirectory *directory = [[VZSharedDirectory alloc] initWithURL:url readOnly:YES];
                VZSingleDirectoryShare *share = [[VZSingleDirectoryShare alloc] initWithDirectory:directory];
                VZVirtioFileSystemDeviceConfiguration *filesystem = [[VZVirtioFileSystemDeviceConfiguration alloc]
                    initWithTag:[NSString stringWithUTF8String:config->shares[i].tag]];
                filesystem.share = share;
                [shares addObject:filesystem];
                [filesystem release];
                [share release];
                [directory release];
            }
#if defined(__arm64__) || defined(__aarch64__)
            if (config->rosetta && [VZLinuxRosettaDirectoryShare availability] == VZLinuxRosettaAvailabilityInstalled) {
                NSError *rosetta_error = nil;
                VZLinuxRosettaDirectoryShare *rosetta = [[VZLinuxRosettaDirectoryShare alloc] initWithError:&rosetta_error];
                if (rosetta != nil) {
                    VZVirtioFileSystemDeviceConfiguration *filesystem = [[VZVirtioFileSystemDeviceConfiguration alloc] initWithTag:@"rosetta"];
                    filesystem.share = rosetta;
                    [shares addObject:filesystem];
                    [filesystem release];
                    [rosetta release];
                }
            }
#endif
            if (shares.count > 0) {
                configuration.directorySharingDevices = shares;
            }
            [shares release];

            if (![configuration validateWithError:&validation]) {
                sbvm_set_nserror(error, "invalid virtual machine configuration", validation);
                [configuration release];
                [boot release];
                return;
            }

            vm->machine = [[VZVirtualMachine alloc] initWithConfiguration:configuration queue:vm->queue];
            vm->machine_delegate = [[SBSandboxMachineDelegate alloc] initWithVMM:vm];
            vm->machine.delegate = vm->machine_delegate;
            vm->listener = [[VZVirtioSocketListener alloc] init];
            vm->listener_delegate = [[SBSandboxSocketDelegate alloc] initWithVMM:vm];
            vm->listener.delegate = vm->listener_delegate;
            VZVirtioSocketDevice *socket = (VZVirtioSocketDevice *)vm->machine.socketDevices.firstObject;
            [socket setSocketListener:vm->listener forPort:config->agent_port];

            [configuration release];
            [boot release];
            [vm->machine startWithCompletionHandler:^(NSError *start_error) {
                if (start_error != nil) {
                    sbvm_push(vm, SBVM_EVENT_STOPPED, -1, NULL, start_error);
                }
            }];
        }
    });

    if (error != NULL && *error != NULL) {
        sbvm_free(vm);
        return NULL;
    }
    return vm;
}

int sbvm_next_event(sbvm *vm, int timeout_ms, sbvm_event *event) {
    struct timespec deadline;
    clock_gettime(CLOCK_REALTIME, &deadline);
    deadline.tv_sec += timeout_ms / 1000;
    deadline.tv_nsec += (long)(timeout_ms % 1000) * 1000000L;
    if (deadline.tv_nsec >= 1000000000L) {
        deadline.tv_sec++;
        deadline.tv_nsec -= 1000000000L;
    }
    pthread_mutex_lock(&vm->mutex);
    while (vm->head == NULL) {
        if (pthread_cond_timedwait(&vm->cond, &vm->mutex, &deadline) != 0) {
            pthread_mutex_unlock(&vm->mutex);
            return 0;
        }
    }
    sbvm_event_node *node = vm->head;
    vm->head = node->next;
    if (vm->head == NULL) {
        vm->tail = NULL;
    }
    pthread_mutex_unlock(&vm->mutex);
    *event = node->event;
    free(node);
    return 1;
}

void sbvm_event_dispose(sbvm_event *event) {
    if (event != NULL) {
        free(event->error);
        event->error = NULL;
    }
}

int sbvm_stop(sbvm *vm, char **error) {
    if (vm == NULL || vm->machine == NULL) {
        return 0;
    }
    dispatch_semaphore_t completed = dispatch_semaphore_create(0);
    __block char *stop_error = NULL;
    __block int needs_stop = 0;
    dispatch_sync(vm->queue, ^{
        VZVirtualMachineState state = vm->machine.state;
        if (state == VZVirtualMachineStateStopped || state == VZVirtualMachineStateError) {
            return;
        }
        if (!vm->machine.canStop) {
            sbvm_set_error(error, "the virtual machine cannot be stopped in its current state");
            return;
        }
        needs_stop = 1;
        dispatch_retain(completed);
        [vm->machine stopWithCompletionHandler:^(NSError *stop_nserror) {
            if (stop_nserror != NULL) {
                stop_error = sbvm_nserror_string(stop_nserror);
            }
            dispatch_semaphore_signal(completed);
            dispatch_release(completed);
        }];
    });
    if (error != NULL && *error != NULL) {
        dispatch_release(completed);
        return -1;
    }
    if (!needs_stop) {
        dispatch_release(completed);
        return 0;
    }
    intptr_t wait = dispatch_semaphore_wait(completed, dispatch_time(DISPATCH_TIME_NOW, 10LL * NSEC_PER_SEC));
    if (wait != 0) {
        sbvm_set_error(error, "virtual machine stop did not complete within 10 seconds");
        dispatch_release(completed);
        return -1;
    }
    dispatch_release(completed);
    if (stop_error != NULL) {
        sbvm_set_error(error, stop_error);
        free(stop_error);
        return -1;
    }
    return 0;
}

int sbvm_is_running(sbvm *vm) {
    if (vm == NULL || vm->machine == NULL) {
        return 0;
    }
    __block int running = 0;
    dispatch_sync(vm->queue, ^{
        running = vm->machine.state == VZVirtualMachineStateRunning;
    });
    return running;
}

void sbvm_connection_release(sbvm *vm, void *connection) {
    if (vm == NULL || connection == NULL) {
        return;
    }
    dispatch_sync(vm->queue, ^{
        if (vm->active_connection == connection) {
            vm->active_connection = NULL;
            [(VZVirtioSocketConnection *)connection release];
        }
    });
}

void sbvm_free(sbvm *vm) {
    if (vm == NULL) {
        return;
    }
    dispatch_sync(vm->queue, ^{
        [vm->machine setDelegate:nil];
        [vm->listener setDelegate:nil];
        [vm->listener release];
        [vm->listener_delegate release];
        [vm->machine_delegate release];
        [vm->machine release];
        if (vm->active_connection != NULL) {
            [(VZVirtioSocketConnection *)vm->active_connection release];
            vm->active_connection = NULL;
        }
        vm->machine = NULL;
        vm->listener = NULL;
        vm->machine_delegate = NULL;
        vm->listener_delegate = NULL;
    });
    dispatch_release(vm->queue);
    sbvm_event_node *node = vm->head;
    while (node != NULL) {
        sbvm_event_node *next = node->next;
        if (node->event.fd >= 0) {
            close(node->event.fd);
        }
        free(node->event.error);
        free(node);
        node = next;
    }
    pthread_cond_destroy(&vm->cond);
    pthread_mutex_destroy(&vm->mutex);
    free(vm);
}

void sbvm_string_free(char *s) {
    free(s);
}
