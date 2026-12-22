#include <stdint.h>
#include <stdbool.h>

enum { RatashChartSlot = 3 };

typedef struct {
    uint8_t labels[RatashChartSlot][32];
    float up[45], down[45];
} RatashReading;

uintptr_t ratash_meter_new(uintptr_t window);
void ratash_meter_close(uintptr_t meter);
void ratash_meter_show(uintptr_t meter, bool active, bool traffic);
void ratash_meter_place(uintptr_t meter, int slot, float x, float y, float w, float h, uint32_t color, uint32_t accent);
void ratash_meter_post(uintptr_t meter, RatashReading reading);
