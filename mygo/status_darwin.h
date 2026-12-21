#include <stdint.h>

typedef struct {
    uint64_t sequence, up, down, count;
    int64_t timestamp;
} RatashSummary;

int ratash_wait_for_change(int fd, uint64_t request, RatashSummary *summary, int timeout);
int ratash_open_at_login(void);
