// Lets the real libfido2 find security keys at the end of Unix sockets, which
// GP_SOFTKEYS names with colons in between. Only for tests.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <poll.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>

struct io {
	void *(*open)(const char *);
	void (*close)(void *);
	int (*read)(void *, unsigned char *, size_t, int);
	int (*write)(void *, const unsigned char *, size_t);
};
int fido_dev_set_io_functions(void *, const struct io *);
int fido_dev_info_set(void *, size_t, const char *, const char *, const char *, const struct io *, const void *);

static void *sock_open(const char *path) {
	struct sockaddr_un a = {.sun_family = AF_UNIX};
	int fd = socket(AF_UNIX, SOCK_SEQPACKET | SOCK_CLOEXEC, 0);
	strncpy(a.sun_path, path, sizeof(a.sun_path) - 1);
	if (fd < 0 || connect(fd, (struct sockaddr *)&a, sizeof(a)) < 0) {
		close(fd);
		return NULL;
	}
	int *p = malloc(sizeof(int));
	*p = fd;
	return p;
}
static void sock_close(void *h) {
	close(*(int *)h);
	free(h);
}
static int sock_read(void *h, unsigned char *buf, size_t len, int ms) {
	struct pollfd p = {.fd = *(int *)h, .events = POLLIN};
	if (poll(&p, 1, ms) != 1)
		return -1;
	return read(p.fd, buf, len) == (ssize_t)len ? (int)len : -1;
}
static int sock_write(void *h, const unsigned char *buf, size_t len) {
	return send(*(int *)h, buf, len, MSG_NOSIGNAL) == (ssize_t)len ? (int)len : -1;
}
static const struct io io = {sock_open, sock_close, sock_read, sock_write};

int fido_dev_info_manifest(void *list, size_t max, size_t *n) {
	char *all = strdup(getenv("GP_SOFTKEYS") ? getenv("GP_SOFTKEYS") : ""), *rest = all, *p;
	*n = 0;
	while ((p = strsep(&rest, ":")) != NULL && *n < max)
		if (*p != 0 && fido_dev_info_set(list, *n, p, "soft", "key", &io, NULL) == 0)
			(*n)++;
	free(all);
	return 0;
}

int fido_dev_open(void *dev, const char *path) {
	int (*real)(void *, const char *) = dlsym(RTLD_NEXT, "fido_dev_open");
	int r = fido_dev_set_io_functions(dev, &io);
	return r != 0 ? r : real(dev, path);
}
