package main

import (
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"os"
	"strings"
	"syscall"

	"github.com/shermp/Kobo-UNCaGED/kobo-uncaged/device"
	"github.com/shermp/Kobo-UNCaGED/uncaged/uc"
)

// result is what Kobo UNCaGED reports when it ends: to the page, to the log, and (through the result file) to
// the script that started it, which shows it in its closing dialog.
type result struct {
	// Status is "ok" (calibre session finished), "exited" (the user left before connecting),
	// "stopped" (KU's page was closed during the session) or "failed"
	Status string
	// Summary says what happened, Advice what to try. Both are for the person holding the Kobo
	Summary string
	Advice  string
}

// lastResult is the result of this run. It starts as a failure so that a crash is not reported as success.
var lastResult = result{Status: "failed", Summary: "Kobo UNCaGED stopped unexpectedly."}

const (
	storageSummary = "The Kobo's storage could not be written to."
	storageAdvice  = "Check the free space on the Kobo, then restart it and try again."
)

// finishedText is the closing message for a failed run. KU's page shows it as HTML, so the text is escaped
// there: it can hold words from outside, such as a computer name typed into a direct connection or the text
// of an error. Outside the browser it is shown as plain text.
func finishedText(r result, inBrowser bool) string {
	if !inBrowser {
		return r.Summary + "\n\n" + r.Advice
	}
	return html.EscapeString(r.Summary) + "<br><br>" + html.EscapeString(r.Advice)
}

// explain turns an error into words for the user. The technical error text still goes to the log.
func explain(err error) (summary, advice string) {
	var calErr uc.CalError
	var kuErr device.KuError
	var opErr *net.OpError
	var dnsErr *net.DNSError
	var errno syscall.Errno
	var netErr net.Error

	// Where we were trying to connect to, when the error knows it
	addr := "calibre's computer"
	if errors.As(err, &opErr) && opErr.Addr != nil {
		addr = opErr.Addr.String()
	}
	dialling := opErr != nil && opErr.Op == "dial"

	switch {
	case errors.As(err, &calErr) && calErr == uc.CalibreNotFound:
		return "calibre was not found on the network.",
			"In calibre choose Connect/share > Start wireless device connection. The Kobo and the computer must be on the same Wi-Fi network. If they are, add a direct connection (the computer's address and port) on Kobo UNCaGED's start page."
	case errors.As(err, &calErr) && calErr == uc.NoPassword:
		return "calibre asked for a password, and no password was accepted.",
			"Use the password set in calibre under Connect/share > Start wireless device connection."
	case errors.As(err, &kuErr):
		switch kuErr {
		case device.ErrBrowserTimeout:
			return "The Kobo's web browser did not open within a minute.",
				"If the Kobo asked for a Wi-Fi network, connect to it and start Kobo UNCaGED again."
		case device.ErrBrowserClosed:
			return "Kobo UNCaGED's page was closed before it could start.", "Start Kobo UNCaGED again and leave its page open."
		case device.ErrSleeping:
			return "The Kobo was asleep.", "Wake the Kobo and start Kobo UNCaGED again."
		case device.ErrUnknownDevice:
			return "This version of Kobo UNCaGED does not know this Kobo model.", "A newer version of Kobo UNCaGED is needed."
		case device.ErrNickelDBus:
			return "NickelDBus did not answer.", "Restart the Kobo and try again."
		}
	case errors.As(err, &dnsErr):
		return fmt.Sprintf("The computer name '%s' could not be found.", dnsErr.Name),
			"Use the computer's IP address in the direct connection instead, and check that the Kobo is connected to Wi-Fi."
	case errors.As(err, &errno):
		switch errno {
		case syscall.ENOSPC, syscall.EROFS:
			return storageSummary, storageAdvice
		case syscall.EACCES, syscall.EPERM:
			// "Not permitted" from a file is the storage; from the network it is something else, left to the end
			if opErr == nil {
				return storageSummary, storageAdvice
			}
		case syscall.ENETUNREACH, syscall.ENETDOWN:
			return "The Kobo is not connected to a network.", "Connect the Kobo to Wi-Fi and start Kobo UNCaGED again."
		case syscall.ECONNREFUSED:
			return fmt.Sprintf("%s refused the connection.", addr),
				"calibre's wireless device connection is not running, or the port is wrong. In calibre choose Connect/share > Start wireless device connection; it shows the port there (9090 unless changed; 8080 is the content server, which Kobo UNCaGED does not use)."
		case syscall.EHOSTUNREACH:
			return fmt.Sprintf("Nothing answered at %s.", addr),
				"Check the address of the direct connection. The computer may be off, asleep or on a different network than the Kobo."
		case syscall.ETIMEDOUT:
			if dialling {
				return fmt.Sprintf("%s did not answer.", addr),
					"Check the address of the direct connection, and that the computer is on, on the same network as the Kobo, and not blocking the port with a firewall."
			}
			return "The connection to calibre went silent.", "Check that calibre is still running and that the Kobo is still on Wi-Fi, then try again."
		case syscall.ECONNRESET, syscall.EPIPE, syscall.ECONNABORTED:
			return "The connection to calibre was cut.", "calibre was closed, or the Wi-Fi connection dropped. Try again."
		}
	case errors.As(err, &netErr) && netErr.Timeout():
		if dialling {
			return fmt.Sprintf("%s did not answer.", addr),
				"Check the address of the direct connection, and that the computer is on and on the same network as the Kobo."
		}
		return "calibre sent nothing for too long, so the connection was closed.", "Check that calibre is still running, then try again."
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "The connection to calibre was cut in the middle of a transfer.", "calibre was closed, or the Wi-Fi connection dropped. Try again."
	case errors.Is(err, os.ErrPermission), errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EROFS):
		return storageSummary, storageAdvice
	}
	// Unknown: give the last, most specific part of the technical message rather than nothing
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 && i+2 < len(msg) {
		msg = msg[i+2:]
	}
	return "Kobo UNCaGED stopped because of an error: " + msg, "The full message is in Kobo UNCaGED's log."
}

// localAddresses lists the Kobo's network addresses, for the log: whether Wi-Fi is up, and on which network,
// is the first thing to know when a connection fails.
func localAddresses() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "unknown (" + err.Error() + ")"
	}
	var out []string
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			out = append(out, ifc.Name+" "+a.String())
		}
	}
	if len(out) == 0 {
		return "none (not connected to a network)"
	}
	return strings.Join(out, ", ")
}

// writeResult saves the result for the script that started us. Line 1 is the status, the rest is the text
// to show. Nothing is written when the script did not ask for it (no KU_RESULTFILE).
func writeResult(r result) {
	path := os.Getenv("KU_RESULTFILE")
	if path == "" {
		return
	}
	text := r.Status + "\n" + r.Summary + "\n"
	if r.Advice != "" {
		text += "\n" + r.Advice + "\n"
	}
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		fmt.Fprintln(os.Stderr, "could not write result file:", err)
	}
}
