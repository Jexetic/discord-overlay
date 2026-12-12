//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"os/exec"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const appName = "DiscordVoiceOverlay"

func runTray(store *ConfigStore, st *State) {
	systray.Run(func() { onTrayReady(store.Get(), st) }, func() {})
}

func openBrowser(u string) { _ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start() }

func onTrayReady(cfg Config, st *State) {
	if !cfg.Complete() {
		openBrowser(cfg.SetupURL()) // first run: ask for the Discord app details
	}
	systray.SetIcon(trayIcon())
	systray.SetTitle("Discord Voice Overlay")
	systray.SetTooltip("Discord Voice Overlay")

	status := systray.AddMenuItem(st.StatusLine(), "")
	status.Disable()
	systray.AddSeparator()
	open := systray.AddMenuItem("Settings...", "Discord app details, colors and the OBS URL")
	copyURL := systray.AddMenuItem("Copy overlay URL for OBS", cfg.OverlayURL())
	autostart := systray.AddMenuItemCheckbox("Start with Windows", "", autostartEnabled())
	signOut := systray.AddMenuItem("Sign out of Discord", "Forget the saved login; Discord will ask again")
	logs := systray.AddMenuItem("Open log folder", "")
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit", "")

	onStateChange = func() {
		line := st.StatusLine()
		status.SetTitle(line)
		systray.SetTooltip("Discord Voice Overlay: " + line)
	}

	go func() {
		for {
			select {
			case <-open.ClickedCh:
				openBrowser(cfg.SetupURL())
			case <-copyURL.ClickedCh:
				if err := setClipboard(cfg.OverlayURL()); err != nil {
					log.Printf("clipboard: %v", err)
				}
			case <-autostart.ClickedCh:
				if autostart.Checked() {
					setAutostart(false)
					autostart.Uncheck()
				} else if setAutostart(true) {
					autostart.Check()
				}
			case <-signOut.ClickedCh:
				clearToken()
				os.Exit(restart())
			case <-logs.ClickedCh:
				_ = exec.Command("explorer", configDir()).Start()
			case <-quit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}

// restart relaunches the helper so it signs in again, then lets this copy exit.
func restart() int {
	exe, err := os.Executable()
	if err != nil {
		return 1
	}
	cmd := exec.Command("cmd", "/c", "timeout /t 2 >nul & start \"\" \""+exe+"\"")
	cmd.SysProcAttr = &windows.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
	return 0
}

func autostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(appName)
	return err == nil
}

func setAutostart(on bool) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		log.Printf("autostart: %v", err)
		return false
	}
	defer k.Close()
	if !on {
		_ = k.DeleteValue(appName)
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return k.SetStringValue(appName, `"`+exe+`"`) == nil
}

func fatal(msg string) {
	log.Print(msg)
	t, _ := windows.UTF16PtrFromString(msg)
	c, _ := windows.UTF16PtrFromString("Discord Voice Overlay")
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONERROR)
	os.Exit(1)
}

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	setClipboardData = user32.NewProc("SetClipboardData")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	moveMemory       = kernel32.NewProc("RtlMoveMemory")
)

func setClipboard(text string) error {
	const cfUnicodeText = 13
	const gmemMoveable = 0x0002
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	if r, _, err := openClipboard.Call(0); r == 0 {
		return err
	}
	defer closeClipboard.Call()
	emptyClipboard.Call()
	size := uintptr(len(u) * 2)
	h, _, err := globalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return err
	}
	p, _, err := globalLock.Call(h)
	if p == 0 {
		return err
	}
	moveMemory.Call(p, uintptr(unsafe.Pointer(&u[0])), size)
	globalUnlock.Call(h)
	if r, _, err := setClipboardData.Call(cfUnicodeText, h); r == 0 {
		return err
	}
	return nil
}

// trayIcon draws a small green "speaking" ring and wraps it as an .ico.
func trayIcon() []byte {
	const n = 32
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	green := color.NRGBA{0x43, 0xb5, 0x81, 0xff}
	blurple := color.NRGBA{0x58, 0x65, 0xf2, 0xff}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			dx, dy := float64(x)-15.5, float64(y)-15.5
			d := dx*dx + dy*dy
			switch {
			case d <= 10*10:
				img.Set(x, y, blurple)
			case d <= 15.5*15.5 && d >= 12.5*12.5:
				img.Set(x, y, green)
			}
		}
	}
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	var ico bytes.Buffer
	_ = binary.Write(&ico, binary.LittleEndian, []uint16{0, 1, 1})
	ico.Write([]byte{n, n, 0, 0})
	_ = binary.Write(&ico, binary.LittleEndian, []uint16{1, 32})
	_ = binary.Write(&ico, binary.LittleEndian, []uint32{uint32(pngBuf.Len()), 22})
	ico.Write(pngBuf.Bytes())
	return ico.Bytes()
}
