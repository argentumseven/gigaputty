//go:build linux && !android && cgo && !nowayland

#include <stdlib.h>
#include <string.h>
#include <wayland-client.h>
#include "_cgo_export.h"

// An independent data device on Gio's existing connection. Never take over
// its clipboard listener, dispatch events here, or request clipboard data.
struct drop_watch {
    uintptr_t token;
    struct wl_surface *surface;
    struct wl_registry *registry;
    struct wl_seat *seat;
    struct wl_data_device_manager *manager;
    struct wl_data_device *device;
    struct wl_data_offer *offer;
    uint32_t seat_id, serial, action;
    int files, active, accept, x, y;
};

static void clear_drag(struct drop_watch *d) {
    if (d->offer) wl_data_offer_destroy(d->offer);
    if (d->active) waylandFileLeave(d->token);
    d->offer = NULL;
    d->action = d->active = d->files = d->accept = 0;
}

static void mime(void *data, struct wl_data_offer *offer, const char *type) {
    struct drop_watch *d = data;
    if (offer == d->offer && !strcmp(type, "text/uri-list")) d->files = 1;
}

static void actions(void *data, struct wl_data_offer *offer, uint32_t mask) {}
static void action(void *data, struct wl_data_offer *offer, uint32_t value) {
    struct drop_watch *d = data;
    if (offer == d->offer) d->action = value;
}

static const struct wl_data_offer_listener types = { mime, actions, action };

static void offered(void *data, struct wl_data_device *device, struct wl_data_offer *offer) {
    struct drop_watch *d = data;
    // A selection arriving during a drag belongs to the clipboard.
    if (!d->active) {
        clear_drag(d);
        d->offer = offer;
        wl_data_offer_add_listener(offer, &types, d);
    }
}

static void selection(void *data, struct wl_data_device *device, struct wl_data_offer *offer) {
    struct drop_watch *d = data;
    if (offer && offer == d->offer) clear_drag(d);
    else if (offer) wl_data_offer_destroy(offer);
}

static void motion(void *data, struct wl_data_device *device, uint32_t time, wl_fixed_t x, wl_fixed_t y) {
    struct drop_watch *d = data;
    if (!d->active) return;
    d->x = wl_fixed_to_int(x);
    d->y = wl_fixed_to_int(y);
    int over = waylandFileMotion(d->token, d->x, d->y, NULL);
    if (d->accept != over) {
        wl_data_offer_accept(d->offer, d->serial, over ? "text/uri-list" : NULL);
        d->accept = over;
    }
}

static void enter(void *data, struct wl_data_device *device, uint32_t serial,
                  struct wl_surface *surface, wl_fixed_t x, wl_fixed_t y, struct wl_data_offer *offer) {
    struct drop_watch *d = data;
    if (!offer || offer != d->offer || !d->files || surface != d->surface) {
        clear_drag(d);
        return;
    }
    d->active = 1;
    d->accept = -1;
    d->serial = serial;
    wl_data_offer_set_actions(offer, WL_DATA_DEVICE_MANAGER_DND_ACTION_COPY, WL_DATA_DEVICE_MANAGER_DND_ACTION_COPY);
    motion(data, device, 0, x, y);
}

static void leave(void *data, struct wl_data_device *device) {
    clear_drag(data);
}

static void drop(void *data, struct wl_data_device *device) {
    struct drop_watch *d = data;
    if (d->active && d->accept && d->action == WL_DATA_DEVICE_MANAGER_DND_ACTION_COPY &&
        waylandFileMotion(d->token, d->x, d->y, d->offer)) d->offer = NULL; // now owned by reader
    clear_drag(d);
}

static const struct wl_data_device_listener events = { offered, enter, leave, motion, drop, selection };

static void global(void *data, struct wl_registry *reg, uint32_t name, const char *type, uint32_t version) {
    struct drop_watch *d = data;
    if (!d->seat && !strcmp(type, "wl_seat") && version >= 5) {
        d->seat_id = name;
        d->seat = wl_registry_bind(reg, name, &wl_seat_interface, 5);
    } else if (!d->manager && !strcmp(type, "wl_data_device_manager") && version >= 3) {
        d->manager = wl_registry_bind(reg, name, &wl_data_device_manager_interface, 3);
    }
    if (!d->device && d->seat && d->manager) {
        d->device = wl_data_device_manager_get_data_device(d->manager, d->seat);
        wl_data_device_add_listener(d->device, &events, d);
    }
}

static void removed(void *data, struct wl_registry *reg, uint32_t name) {
    struct drop_watch *d = data;
    if (!d->seat || name != d->seat_id) return;
    clear_drag(d);
    if (d->device) wl_data_device_release(d->device);
    wl_seat_release(d->seat);
    d->device = NULL;
    d->seat = NULL;
}

static const struct wl_registry_listener registry = { global, removed };

struct drop_watch *watch_drops(struct wl_display *disp, struct wl_surface *surface, uintptr_t token) {
    struct drop_watch *d = calloc(1, sizeof(*d));
    if (!d) return NULL;
    d->token = token;
    d->surface = surface;
    d->registry = wl_display_get_registry(disp);
    wl_registry_add_listener(d->registry, &registry, d);
    return d;
}

void stop_drops(struct drop_watch *d) {
    removed(d, d->registry, d->seat_id);
    if (d->manager) wl_data_device_manager_destroy(d->manager);
    wl_registry_destroy(d->registry);
    free(d);
}
