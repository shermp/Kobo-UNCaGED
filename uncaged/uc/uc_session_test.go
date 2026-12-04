package uc

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClient is a device with one book on it. It keeps what it is asked to log.
type fakeClient struct {
	port     int
	failSave bool
	mu       sync.Mutex
	logs     []string
}

func (f *fakeClient) SelectCalibreInstance(ci []CalInstance) CalInstance { return ci[0] }
func (f *fakeClient) GetClientOptions() (ClientOptions, error) {
	opts := ClientOptions{ClientName: "test", DeviceName: "test", DeviceModel: "test", SupportedExt: []string{"epub"}}
	opts.DirectConnect = CalInstance{Host: "127.0.0.1", TCPPort: f.port, Name: "test"}
	return opts, nil
}
func (f *fakeClient) GetDeviceBookList() ([]BookCountDetails, error) {
	return []BookCountDetails{{UUID: "uuid-old", Lpath: "Old Author/Old Book.epub", Extension: ".epub"}}, nil
}
func (f *fakeClient) GetMetadataIter(books []BookID) MetadataIter     { return nil }
func (f *fakeClient) GetDeviceInfo() (DeviceInfo, error)              { return DeviceInfo{}, nil }
func (f *fakeClient) SetDeviceInfo(devInfo DeviceInfo) error          { return nil }
func (f *fakeClient) SetLibraryInfo(libInfo CalibreLibraryInfo) error { return nil }
func (f *fakeClient) UpdateMetadata(mdList []CalibreBookMeta) error   { return nil }
func (f *fakeClient) GetPassword(ci CalibreInitInfo) (string, error)  { return "", nil }
func (f *fakeClient) GetFreeSpace() uint64                            { return 1 << 30 }
func (f *fakeClient) CheckLpath(lpath string) string                  { return lpath }
func (f *fakeClient) DeleteBook(book BookID) error                    { return nil }
func (f *fakeClient) UpdateStatus(status Status, progress int)        {}
func (f *fakeClient) SetExitChannel(exitChan chan<- bool)             {}
func (f *fakeClient) GetBook(book BookID, filePos int64) (io.ReadCloser, int64, error) {
	return ioutil.NopCloser(strings.NewReader("12345")), 5, nil
}
func (f *fakeClient) SaveBook(md CalibreBookMeta, book io.Reader, len int, lastBook bool) error {
	if f.failSave {
		return errors.New("disk full")
	}
	_, err := io.CopyN(ioutil.Discard, book, int64(len))
	return err
}
func (f *fakeClient) LogPrintf(logLevel LogLevel, format string, a ...interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logs = append(f.logs, fmt.Sprintf(format, a...))
}
func (f *fakeClient) log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.logs, "\n")
}

// fakeCalibre plays calibre's side of the wireless device connection
type fakeCalibre struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

// send writes one request the way calibre frames it: <length>[opcode, {...}]
func (fc *fakeCalibre) send(op calOpCode, json string) {
	frame := fmt.Sprintf("[%d,%s]", int(op), json)
	if _, err := fmt.Fprintf(fc.conn, "%d%s", len(frame), frame); err != nil {
		fc.t.Errorf("fake calibre: write failed: %v", err)
	}
}

// reply reads one answer from the device
func (fc *fakeCalibre) reply() string {
	sz, err := fc.r.ReadBytes('[')
	if err != nil {
		fc.t.Errorf("fake calibre: no reply: %v", err)
		return ""
	}
	fc.r.UnreadByte()
	n, _ := strconv.Atoi(string(bytes.TrimSuffix(sz, []byte("["))))
	buf := make([]byte, n)
	if _, err = io.ReadFull(fc.r, buf); err != nil {
		fc.t.Errorf("fake calibre: short reply: %v", err)
	}
	return string(buf)
}

func (fc *fakeCalibre) sendBook(n, total int, lpath string) {
	fc.send(sendBook, fmt.Sprintf(`{"totalBooks":%d,"thisBook":%d,"lpath":%q,"length":5,"wantsSendOkToSendbook":true,`+
		`"canSupportLpathChanges":true,"willStreamBinary":true,"willStreamBooks":true,"metadata":{"lpath":%q,"uuid":"uuid-%d","title":"t"}}`,
		total, n, lpath, lpath, n))
	fc.reply() // ok to send
	fc.conn.Write([]byte("abcde"))
}

// runSession starts a fake calibre, connects the library to it, and returns the session's log and its error
func runSession(t *testing.T, client *fakeClient, script func(fc *fakeCalibre)) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	client.port = ln.Addr().(*net.TCPAddr).Port
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(10 * time.Second))
		fc := &fakeCalibre{t: t, conn: conn, r: bufio.NewReader(conn)}
		// What every session starts with
		fc.send(getInitializationInfo, `{"calibre_version":[9,19,0],"currentLibraryName":"Test Library","currentLibraryUUID":"lib-uuid"}`)
		fc.reply()
		fc.send(getDeviceInformation, `{}`)
		fc.reply()
		fc.send(getBookCount, `{"canStream":true,"canScan":true,"willUseCachedMetadata":true}`)
		fc.reply() // the count
		fc.reply() // the one book
		fc.send(sendBooklists, `{"count":0}`)
		script(fc)
	}()
	cc, err := New(client, false)
	if err != nil {
		t.Fatal(err)
	}
	err = cc.Start()
	<-done
	return client.log(), err
}

func wantLines(t *testing.T, log string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(log, w) {
			t.Errorf("log does not contain %q\nlog:\n%s", w, log)
		}
	}
}

// A session in which calibre sends two books, deletes one and fetches one: the log says what was done
// without debug logging, and without naming the books.
func TestSessionLog(t *testing.T) {
	log, err := runSession(t, &fakeClient{}, func(fc *fakeCalibre) {
		fc.sendBook(0, 2, "New Author/First Title.epub")
		fc.sendBook(1, 2, "New Author/Second Title.epub")
		fc.send(deleteBook, `{"lpaths":["Old Author/Old Book.epub"]}`)
		fc.reply() // ok
		fc.reply() // uuid of the deleted book
		fc.send(getBookFileSegment, `{"lpath":"New Author/First Title.epub","position":0,"canStream":true,"canStreamBinary":true}`)
		fc.reply()
		io.ReadFull(fc.r, make([]byte, 5))
	})
	if err != nil {
		t.Errorf("session ended with an error: %v", err)
	}
	t.Logf("session log:\n%s", log)
	wantLines(t, log,
		"Connecting to calibre at 127.0.0.1:",
		"Connected to calibre after ",
		"calibre 9.19.0, library 'Test Library', password not required",
		"Sent calibre the list of the 1 book(s) on the device",
		"calibre has no metadata changes to send",
		"calibre is sending 2 book(s)",
		"Received 2 book(s), 10 bytes, in ",
		"calibre asked to delete 1 book(s)",
		"Sent a book to calibre (5 bytes)",
		"calibre closed the connection",
		"1 book(s) on the device at the start, 2 received (10 bytes), 1 deleted, 1 sent to calibre, metadata updated for 0",
	)
	for _, name := range []string{"First Title", "Second Title", "Old Book", "Author"} {
		if strings.Contains(log, name) {
			t.Errorf("the log names a book (%q)\nlog:\n%s", name, log)
		}
	}
}

// When a book cannot be saved, the log says which book and which of calibre's requests failed
func TestSessionLogFailedBook(t *testing.T) {
	log, err := runSession(t, &fakeClient{failSave: true}, func(fc *fakeCalibre) {
		fc.sendBook(0, 3, "New Author/First Title.epub")
		fc.r.ReadByte() // wait for the device to give up
	})
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("expected the save error, got: %v", err)
	}
	wantLines(t, log,
		"Book 1 of 3 could not be saved (New Author/First Title.epub, 5 bytes); 0 of this run were saved before it",
		"Failed while handling calibre's request SEND_BOOK (8)",
		"0 received (0 bytes)",
	)
}

// A connection that cannot be made is logged with how long the attempt took
func TestConnectFailureLog(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	client := &fakeClient{port: ln.Addr().(*net.TCPAddr).Port}
	ln.Close() // nothing listens on this port any more
	cc, err := New(client, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = cc.Start(); err == nil {
		t.Fatal("expected a connection error")
	}
	wantLines(t, client.log(), "Connecting to calibre at 127.0.0.1:", "No connection after ")
	if strings.Contains(client.log(), "Session lasted") {
		t.Errorf("a session summary was logged although no session started\nlog:\n%s", client.log())
	}
}

func TestLogHelpers(t *testing.T) {
	for n, want := range map[int64]string{0: "0 bytes", 1023: "1023 bytes", 1536: "1.5 kB", 5 << 20: "5.0 MB", 3 << 30: "3.00 GB"} {
		if got := formatBytes(n); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", n, got, want)
		}
	}
	for d, want := range map[time.Duration]string{200 * time.Microsecond: "under 1 ms", 35 * time.Millisecond: "35 ms",
		2400 * time.Millisecond: "2.4 s", 105 * time.Second: "1 min 45 s", 131 * time.Second: "2 min 11 s"} {
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%v) = %q, want %q", d, got, want)
		}
	}
	if got := versionString([]int{9, 19, 0}); got != "9.19.0" {
		t.Errorf("versionString = %q", got)
	}
	if got := versionString(nil); got != "(version not given)" {
		t.Errorf("versionString(nil) = %q", got)
	}
	if got := sendBook.String(); got != "SEND_BOOK (8)" {
		t.Errorf("sendBook.String() = %q", got)
	}
	if got := calOpCode(99).String(); got != "unknown request (99)" {
		t.Errorf("calOpCode(99).String() = %q", got)
	}
}
