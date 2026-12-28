#ifndef BETTY_CHANNEL_DARWIN_H
#define BETTY_CHANNEL_DARWIN_H
#include <stdint.h>
long long betty_channel_open_l2cap(const char *address, unsigned short psm, int *error);
long long betty_channel_open_rfcomm(const char *address, const char *service_uuid, int *error);
int betty_channel_read(long long channel_id, void *buffer, int maximum, int timeout_ms, int *error);
int betty_channel_write(long long channel_id, void *data, int length);
int betty_channel_close(long long channel_id);
#endif
