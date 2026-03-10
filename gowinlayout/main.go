package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowText            = user32.NewProc("GetWindowTextW")
	procGetWindowTextLen         = user32.NewProc("GetWindowTextLengthW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procMoveWindow               = user32.NewProc("MoveWindow")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procShowWindow               = user32.NewProc("ShowWindow")
)

var (
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	procOpenProcess       = kernel32.NewProc("OpenProcess")
	procCloseHandle       = kernel32.NewProc("CloseHandle")
	psapi                 = windows.NewLazySystemDLL("psapi.dll")
	procGetModuleBaseName = psapi.NewProc("GetModuleBaseNameW")
)

const (
	SM_CXSCREEN = 0
	SM_CYSCREEN = 1

	PROCESS_QUERY_INFORMATION = 0x0400
	PROCESS_VM_READ           = 0x0010
	SW_RESTORE                = 9
)

type Window struct {
	Hwnd        uintptr
	Title       string
	ProcessName string
}

// 获取窗口标题
func getWindowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLen.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	procGetWindowText.Call(
		hwnd,
		uintptr(unsafe.Pointer(&buf[0])),
		length+1,
	)
	return syscall.UTF16ToString(buf)
}

// 获取进程名
func getProcessName(pid uint32) string {
	handle, _, _ := procOpenProcess.Call(
		PROCESS_QUERY_INFORMATION|PROCESS_VM_READ,
		0,
		uintptr(pid),
	)
	if handle == 0 {
		return ""
	}
	defer procCloseHandle.Call(handle)

	buf := make([]uint16, 260)
	procGetModuleBaseName.Call(
		handle,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	return syscall.UTF16ToString(buf)
}

// 枚举可见窗口
func enumWindows() []Window {
	list := []Window{}
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		visible, _, _ := procIsWindowVisible.Call(hwnd)
		if visible == 0 {
			return 1
		}
		title := getWindowText(hwnd)
		if title == "" {
			return 1
		}
		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		processName := getProcessName(pid)
		list = append(list, Window{
			Hwnd:        hwnd,
			Title:       title,
			ProcessName: processName,
		})
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return list
}

// 获取屏幕分辨率
func getScreenSize() (int32, int32) {
	w, _, _ := procGetSystemMetrics.Call(SM_CXSCREEN)
	h, _, _ := procGetSystemMetrics.Call(SM_CYSCREEN)
	return int32(w), int32(h)
}

// 移动窗口
func moveWindow(hwnd uintptr, x, y, w, h int32) {
	procMoveWindow.Call(hwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

// 激活窗口，确保不是最小化
func activateWindow(hwnd uintptr) {
	procShowWindow.Call(hwnd, SW_RESTORE)
	procSetForegroundWindow.Call(hwnd)
}

// 按进程名查找窗口
func findWindowByProcess(list []Window, name string) *Window {
	for _, w := range list {
		if strings.EqualFold(w.ProcessName, name) {
			return &w
		}
	}
	return nil
}

func main() {
	list := enumWindows()

	fmt.Println("Found windows:\n")
	for i, w := range list {
		fmt.Printf("%d  %s (%s)\n", i+1, w.Title, w.ProcessName)
	}

	var w1, w2 *Window

	if len(os.Args) == 3 {
		w1 = findWindowByProcess(list, os.Args[1])
		w2 = findWindowByProcess(list, os.Args[2])
		if w1 == nil || w2 == nil {
			fmt.Println("指定程序窗口未找到")
			return
		}
	} else {
		var a, b int
		fmt.Print("\nChoose first window: ")
		fmt.Scan(&a)
		fmt.Print("Choose second window: ")
		fmt.Scan(&b)
		if a < 1 || b < 1 || a > len(list) || b > len(list) {
			fmt.Println("invalid selection")
			return
		}
		w1 = &list[a-1]
		w2 = &list[b-1]
	}

	width, height := getScreenSize()
	half := width / 2

	// 移动第一个窗口
	activateWindow(w1.Hwnd)
	time.Sleep(300 * time.Millisecond)
	moveWindow(w1.Hwnd, 0, 0, half, height)

	// 移动第二个窗口
	activateWindow(w2.Hwnd)
	time.Sleep(300 * time.Millisecond)
	moveWindow(w2.Hwnd, half, 0, half, height)

	fmt.Println("\nWindows arranged successfully")
}
