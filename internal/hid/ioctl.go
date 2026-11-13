package hid

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	iocWrite = 1
	iocRead  = 2
)

func ioc(dir, typ, nr, size uintptr) uintptr {
	return dir<<30 | size<<16 | typ<<8 | nr
}

// HIDIOCSFEATURE(len) and HIDIOCGFEATURE(len) from <linux/hidraw.h>.
func hidiocsfeature(n int) uintptr { return ioc(iocWrite|iocRead, 'H', 0x06, uintptr(n)) }
func hidiocgfeature(n int) uintptr { return ioc(iocWrite|iocRead, 'H', 0x07, uintptr(n)) }

// Dev is an open hidraw node that talks 64-byte feature reports without report ID.
type Dev struct {
	fd   int
	path string
}

func Open(path string) (*Dev, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &Dev{fd: fd, path: path}, nil
}

func (d *Dev) Close() error { return unix.Close(d.fd) }

// SetFeature sends a 64-byte feature report (report ID 0 is prepended).
func (d *Dev) SetFeature(data [ConfigReportLen]byte) error {
	var buf [ConfigReportLen + 1]byte
	copy(buf[1:], data[:])
	if err := d.ioctl(hidiocsfeature(len(buf)), buf[:]); err != nil {
		return fmt.Errorf("%s: SFEATURE: %w", d.path, err)
	}
	return nil
}

// GetFeature reads a 64-byte feature report (report ID 0).
func (d *Dev) GetFeature() ([ConfigReportLen]byte, error) {
	var buf [ConfigReportLen + 1]byte
	var out [ConfigReportLen]byte
	if err := d.ioctl(hidiocgfeature(len(buf)), buf[:]); err != nil {
		return out, fmt.Errorf("%s: GFEATURE: %w", d.path, err)
	}
	copy(out[:], buf[1:])
	return out, nil
}

func (d *Dev) ioctl(req uintptr, buf []byte) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(d.fd), req, uintptr(unsafe.Pointer(&buf[0])))
	if errno != 0 {
		return errno
	}
	return nil
}
