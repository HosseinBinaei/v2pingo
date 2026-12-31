//go:build !linux

package mobile

import (
	"errors"
	"os"
)

// tunNameFromFd is only implemented on Android/Linux; the tunnel cannot be
// started on other platforms.
func tunNameFromFd(fd int) (string, error) {
	return "", errors.New("tun is only supported on Android")
}

func closeFD(fd int) {
	_ = os.NewFile(uintptr(fd), "tun").Close()
}
