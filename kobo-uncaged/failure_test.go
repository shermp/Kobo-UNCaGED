package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/shermp/Kobo-UNCaGED/kobo-uncaged/device"
	"github.com/shermp/Kobo-UNCaGED/uncaged/uc"
)

// dialErr builds the error net.Dial gives for a failed connection, wrapped the way Kobo UNCaGED wraps it.
func dialErr(errno syscall.Errno) error {
	op := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(192, 168, 0, 142), Port: 9090},
		Err: os.NewSyscallError("connect", errno)}
	return fmt.Errorf("Start: establishing connection failed: %w",
		fmt.Errorf("establishTCP: %w", fmt.Errorf("Connect: error dialling Calibre: %w", op)))
}

func TestExplain(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string // must appear in the summary
	}{
		{"wifi off", dialErr(syscall.ENETUNREACH), "not connected to a network"},
		{"port closed", dialErr(syscall.ECONNREFUSED), "192.168.0.142:9090 refused the connection"},
		{"no such host on the network", dialErr(syscall.EHOSTUNREACH), "Nothing answered at 192.168.0.142:9090"},
		{"dial timed out", dialErr(syscall.ETIMEDOUT), "192.168.0.142:9090 did not answer"},
		{"calibre not found", fmt.Errorf("New: Could not find calibre instance: %w", uc.CalibreNotFound), "calibre was not found"},
		{"password", uc.NoPassword, "asked for a password"},
		{"browser", fmt.Errorf("New: %w", device.ErrBrowserTimeout), "web browser did not open"},
		{"asleep", fmt.Errorf("New: %w. Aborting", device.ErrSleeping), "asleep"},
		{"unknown model", fmt.Errorf("New: failed to get kobo info: %w", fmt.Errorf("New: %w (model ID x)", device.ErrUnknownDevice)), "does not know this Kobo model"},
		{"read deadline", fmt.Errorf("Start: packet reading failed: %w", fmt.Errorf("readTCP: connection timed out: %w",
			&net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded})), "sent nothing for too long"},
		{"reset", fmt.Errorf("writeTCP: write to tcp connection failed: %w",
			&net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.ECONNRESET)}), "was cut"},
		{"something else", fmt.Errorf("New: failed to read metadata file: %w", errors.New("readMDfile: unexpected first JSON token. '[' expected")), "'[' expected"},
	}
	for _, c := range cases {
		summary, advice := explain(c.err)
		if !strings.Contains(summary, c.want) {
			t.Errorf("%s: summary %q does not contain %q", c.name, summary, c.want)
		}
		if advice == "" {
			t.Errorf("%s: no advice given", c.name)
		}
	}
}

func TestWriteResult(t *testing.T) {
	path := t.TempDir() + "/ku.result"
	os.Setenv("KU_RESULTFILE", path)
	defer os.Unsetenv("KU_RESULTFILE")
	writeResult(result{Status: "failed", Summary: "The Kobo is not connected to a network.", Advice: "Connect the Kobo to Wi-Fi."})
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "failed\nThe Kobo is not connected to a network.\n\nConnect the Kobo to Wi-Fi.\n"
	if string(got) != want {
		t.Errorf("result file is %q, want %q", got, want)
	}
}
