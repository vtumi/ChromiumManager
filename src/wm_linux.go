//go:build linux && !android

package main

import (
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

type xContext struct {
	mu   sync.Mutex
	conn *xgb.Conn
	root xproto.Window

	// Cached atoms
	atomClientList xproto.Atom
	atomPID        xproto.Atom
	atomActiveWin  xproto.Atom
	atomCloseWin   xproto.Atom
}

var xCtx xContext

func (x *xContext) ensureConn() error {
	if x.conn != nil {
		return nil
	}
	conn, err := xgb.NewConn()
	if err != nil {
		return err
	}
	x.conn = conn
	x.root = xproto.Setup(conn).DefaultScreen(conn).Root
	x.atomClientList = internAtom(conn, "_NET_CLIENT_LIST")
	x.atomPID = internAtom(conn, "_NET_WM_PID")
	x.atomActiveWin = internAtom(conn, "_NET_ACTIVE_WINDOW")
	x.atomCloseWin = internAtom(conn, "_NET_CLOSE_WINDOW")
	return nil
}

func (x *xContext) reset() {
	if x.conn != nil {
		x.conn.Close()
		x.conn = nil
	}
}

func internAtom(conn *xgb.Conn, name string) xproto.Atom {
	reply, err := xproto.InternAtom(conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	return reply.Atom
}

func (x *xContext) managedWindows() []xproto.Window {
	if x.atomClientList == 0 {
		return nil
	}
	reply, err := xproto.GetProperty(x.conn, false, x.root, x.atomClientList,
		xproto.AtomWindow, 0, 1024).Reply()
	if err != nil || reply.Format != 32 {
		return nil
	}
	windows := make([]xproto.Window, 0, len(reply.Value)/4)
	for i := 0; i+4 <= len(reply.Value); i += 4 {
		windows = append(windows, xproto.Window(xgb.Get32(reply.Value[i:])))
	}
	return windows
}

func (x *xContext) windowsByPID(pid uint32) []xproto.Window {
	if x.atomPID == 0 {
		return nil
	}
	var matches []xproto.Window
	for _, window := range x.managedWindows() {
		reply, err := xproto.GetProperty(x.conn, false, window, x.atomPID,
			xproto.AtomCardinal, 0, 1).Reply()
		if err == nil && reply.Format == 32 && len(reply.Value) >= 4 && xgb.Get32(reply.Value) == pid {
			matches = append(matches, window)
		}
	}
	return matches
}

func activateManagerWindow() error {
	xCtx.mu.Lock()
	defer xCtx.mu.Unlock()
	if err := xCtx.ensureConn(); err != nil {
		return fmt.Errorf("activate the Manager window on X11: %w", err)
	}
	if xCtx.atomActiveWin == 0 {
		return fmt.Errorf("the window manager does not support window activation")
	}
	for _, window := range xCtx.managedWindows() {
		reply, err := xproto.GetProperty(xCtx.conn, false, window, xproto.AtomWmClass,
			xproto.AtomString, 0, 64).Reply()
		if err != nil || reply.Format != 8 {
			continue
		}
		_, class, _ := strings.Cut(string(reply.Value), "\x00")
		if strings.TrimSuffix(class, "\x00") == managerWindowClass {
			xCtx.activateWindow(window)
			return nil
		}
	}
	return fmt.Errorf("the Manager window is not available on this display")
}

func (x *xContext) activateWindow(window xproto.Window) {
	sendClientMsg(x.conn, x.root, window, x.atomActiveWin, [5]uint32{2, 0, 0, 0, 0})
	x.conn.Sync()
}

func sendClientMsg(conn *xgb.Conn, root, win xproto.Window, atom xproto.Atom, data [5]uint32) {
	event := xproto.ClientMessageEvent{
		Format: 32,
		Window: win,
		Type:   atom,
		Data:   xproto.ClientMessageDataUnionData32New(data[:]),
	}
	xproto.SendEvent(conn, false, root,
		xproto.EventMaskSubstructureRedirect|xproto.EventMaskSubstructureNotify,
		string(event.Bytes()))
}

func bringWindowToFront(pid uint32) {
	xCtx.mu.Lock()
	defer xCtx.mu.Unlock()

	if err := xCtx.ensureConn(); err != nil {
		log.Printf("[Window] X server connection failed: %v", err)
		return
	}

	wins := xCtx.windowsByPID(pid)
	if len(wins) == 0 {
		return
	}

	if xCtx.atomActiveWin == 0 {
		return
	}
	xCtx.activateWindow(wins[0])
}

func closeWindowsByPID(pid uint32) {
	xCtx.mu.Lock()
	defer xCtx.mu.Unlock()

	if err := xCtx.ensureConn(); err != nil {
		log.Printf("[Window] X server connection failed: %v", err)
		return
	}

	wins := xCtx.windowsByPID(pid)
	if len(wins) == 0 {
		return
	}

	if xCtx.atomCloseWin == 0 {
		return
	}
	for _, win := range wins {
		sendClientMsg(xCtx.conn, xCtx.root, win, xCtx.atomCloseWin, [5]uint32{0, 2, 0, 0, 0})
	}
	xCtx.conn.Sync()
}
