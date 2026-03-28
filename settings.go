package main

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 constants
const (
	wsOverlapped = 0x00000000
	wsCaption    = 0x00C00000
	wsSysMenu    = 0x00080000
	wsVisible    = 0x10000000
	wsChild      = 0x40000000
	wsTabStop    = 0x00010000

	wmDestroy = 0x0002
	wmPaint   = 0x000F
	wmClose   = 0x0010
	wmCommand = 0x0111
	wmHScroll = 0x0114

	bsPushButton = 0x00000000
	ssLeft       = 0x00000000

	tbsHorz    = 0x0000
	tbsNoTicks = 0x0010
	tbmSetRange = 0x0406
	tbmSetPos   = 0x0405
	tbmGetPos   = 0x0400

	swShow        = 5
	cwUseDefault  = 0x80000000
	psSolid       = 0
	psDash        = 1
	transparentBk = 1
	wmTimer       = 0x0113
	iccBarClasses = 0x00000004
	idcArrow      = 32512
	bnClicked     = 0

	colorBtnFace     = 15
	wmCtlColorStatic = 0x0138
	wmSetFont        = 0x0030
)

// Control IDs
const (
	idMinTrack      = 1001
	idMaxTrack      = 1002
	idGammaLowTrack = 1003
	idGammaHighTrack = 1004
	idDeadZoneTrack   = 1005
	idSmoothingTrack  = 1006
	idCctMinTrack     = 1007
	idCctMaxTrack     = 1008
	idCctDZTrack      = 1009
	idBtnApply        = 1010
	idBtnClose        = 1011
)

// Colors (COLORREF = 0x00BBGGRR)
const (
	clrGraphBg   = 0x00232323
	clrGrid      = 0x003C3C3C
	clrCurve     = 0x00FFB464 // light blue
	clrCalCurve  = 0x004080FF // calibrated curve (orange)
	clrMinMax    = 0x000088FF // orange limits
	clrText      = 0x00B4B4B4
	clrCalPoint   = 0x006464FF // red dots
	clrCrosshair  = 0x0064FF64 // bright green
	clrDarkBg     = 0x001E1E1E // window background
	clrLightText  = 0x00E0E0E0 // label text
	clrAccent     = 0x00D59B5B // section headers (blue accent, BGR)
)

type wPOINT struct{ X, Y int32 }

type wRECT struct{ Left, Top, Right, Bottom int32 }

type wMSG struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      wPOINT
}

type wPAINTSTRUCT struct {
	HDC         uintptr
	FErase      int32
	RcPaint     wRECT
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type wWNDCLASSEX struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type wINITCOMMONCONTROLSEX struct {
	DwSize uint32
	DwICC  uint32
}

// DLL procs
var (
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")
	gdi32DLL    = windows.NewLazySystemDLL("gdi32.dll")
	comctl32DLL = windows.NewLazySystemDLL("comctl32.dll")
	dwmapiDLL   = windows.NewLazySystemDLL("dwmapi.dll")
	uxthemeDLL  = windows.NewLazySystemDLL("uxtheme.dll")

	procGetModuleHandleW = kernel32DLL.NewProc("GetModuleHandleW")

	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procShowWindow       = user32.NewProc("ShowWindow")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procSendMessageW     = user32.NewProc("SendMessageW")
	procInvalidateRect   = user32.NewProc("InvalidateRect")
	procBeginPaint       = user32.NewProc("BeginPaint")
	procEndPaint         = user32.NewProc("EndPaint")
	procLoadCursorW      = user32.NewProc("LoadCursorW")
	procAdjustWindowRect = user32.NewProc("AdjustWindowRectEx")
	procSetWindowTextW   = user32.NewProc("SetWindowTextW")
	procFillRect         = user32.NewProc("FillRect")

	procCreatePen        = gdi32DLL.NewProc("CreatePen")
	procCreateSolidBrush = gdi32DLL.NewProc("CreateSolidBrush")
	procSelectObject     = gdi32DLL.NewProc("SelectObject")
	procDeleteObject     = gdi32DLL.NewProc("DeleteObject")
	procSetBkMode        = gdi32DLL.NewProc("SetBkMode")
	procSetTextColor     = gdi32DLL.NewProc("SetTextColor")
	procTextOutW         = gdi32DLL.NewProc("TextOutW")
	procPolyline         = gdi32DLL.NewProc("Polyline")
	procEllipse          = gdi32DLL.NewProc("Ellipse")

	procSetTimer  = user32.NewProc("SetTimer")
	procKillTimer = user32.NewProc("KillTimer")

	procCreateFontW          = gdi32DLL.NewProc("CreateFontW")
	procSetBkColor           = gdi32DLL.NewProc("SetBkColor")
	procDwmSetWindowAttribute = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	procSetWindowTheme       = uxthemeDLL.NewProc("SetWindowTheme")

	procInitCommonControlsEx = comctl32DLL.NewProc("InitCommonControlsEx")
)

// Graph area in client coordinates
var graphArea = wRECT{Left: 45, Top: 15, Right: 480, Bottom: 245}

// Settings window state
var (
	settingsOpen bool
	settingsMu   sync.Mutex
	settingsCfg  Config
	settingsCal  []CalibrationPoint
	settingsHwnd uintptr

	hMinTrack, hMaxTrack, hGammaLowTrack, hGammaHighTrack                 uintptr
	hDeadZoneTrack, hSmoothingTrack                                       uintptr
	hCctMinTrack, hCctMaxTrack, hCctDZTrack                               uintptr
	hMinVal, hMaxVal, hGammaLowVal, hGammaHighVal                         uintptr
	hDeadZoneVal, hSmoothingVal                                           uintptr
	hCctMinVal, hCctMaxVal, hCctDZVal                                     uintptr
	headerHandles                                                          []uintptr
	darkBrush, settingsFont, settingsFontBold, settingsFontSmall           uintptr
)

var configUpdateCh = make(chan Config, 1)

// Live sensor data (updated from sensor loop, read by settings window)
var (
	liveLuxBits       uint64 // atomic, float64 via math.Float64bits
	liveBrightnessVal int64  // atomic
	liveCCTBits       uint64 // atomic, float64 via math.Float64bits
)

func setLiveLux(lux float64) {
	atomic.StoreUint64(&liveLuxBits, math.Float64bits(lux))
}

func getLiveLux() float64 {
	return math.Float64frombits(atomic.LoadUint64(&liveLuxBits))
}

func setLiveBrightness(b int) {
	atomic.StoreInt64(&liveBrightnessVal, int64(b))
}

func getLiveBrightness() int {
	return int(atomic.LoadInt64(&liveBrightnessVal))
}

func setLiveCCT(cct float64) {
	atomic.StoreUint64(&liveCCTBits, math.Float64bits(cct))
}

func getLiveCCT() float64 {
	return math.Float64frombits(atomic.LoadUint64(&liveCCTBits))
}

func openSettings(cfg Config, cal *CalibrationStore) {
	settingsMu.Lock()
	if settingsOpen {
		settingsMu.Unlock()
		return
	}
	settingsOpen = true
	settingsMu.Unlock()

	// Copy calibration points
	cal.mu.Lock()
	calCopy := make([]CalibrationPoint, len(cal.Points))
	copy(calCopy, cal.Points)
	cal.mu.Unlock()

	go runSettingsWindow(cfg, calCopy)
}

func runSettingsWindow(cfg Config, calPoints []CalibrationPoint) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer func() {
		settingsMu.Lock()
		settingsOpen = false
		settingsMu.Unlock()
	}()

	settingsCfg = cfg
	settingsCal = calPoints

	var icc wINITCOMMONCONTROLSEX
	icc.DwSize = uint32(unsafe.Sizeof(icc))
	icc.DwICC = iccBarClasses
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	// Create dark theme resources
	if darkBrush == 0 {
		darkBrush, _, _ = procCreateSolidBrush.Call(clrDarkBg)
	}
	if settingsFont == 0 {
		fontName, _ := syscall.UTF16PtrFromString("Segoe UI")
		settingsFont, _, _ = procCreateFontW.Call(
			^uintptr(13), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0,
			uintptr(unsafe.Pointer(fontName)),
		)
		settingsFontBold, _, _ = procCreateFontW.Call(
			^uintptr(13), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0,
			uintptr(unsafe.Pointer(fontName)),
		)
		settingsFontSmall, _, _ = procCreateFontW.Call(
			^uintptr(9), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0,
			uintptr(unsafe.Pointer(fontName)),
		)
	}
	headerHandles = nil

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("ALSSettingsWnd")
	cursor, _, _ := procLoadCursorW.Call(0, idcArrow)

	wc := wWNDCLASSEX{
		CbSize:        uint32(unsafe.Sizeof(wWNDCLASSEX{})),
		LpfnWndProc:   windows.NewCallback(settingsWndProc),
		HInstance:     hInstance,
		HCursor:       cursor,
		HbrBackground: darkBrush,
		LpszClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	style := uintptr(wsOverlapped | wsCaption | wsSysMenu)
	rc := wRECT{Left: 0, Top: 0, Right: 500, Bottom: 635}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&rc)), style, 0, 0)

	title, _ := syscall.UTF16PtrFromString("Настройки яркости")
	hwnd, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		style,
		uintptr(cwUseDefault), uintptr(cwUseDefault),
		uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top),
		0, 0, hInstance, 0,
	)
	settingsHwnd = hwnd

	// Dark title bar (Windows 10 1809+ / Windows 11)
	darkMode := int32(1)
	procDwmSetWindowAttribute.Call(hwnd, 20,
		uintptr(unsafe.Pointer(&darkMode)), 4)

	createControls(hwnd, hInstance)
	syncTrackbars()

	procShowWindow.Call(hwnd, swShow)
	procSetTimer.Call(hwnd, 1, 500, 0) // refresh live indicator every 500ms

	var msg wMSG
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if ret == 0 || int32(ret) == -1 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func createControls(hwnd, hInstance uintptr) {
	staticCls, _ := syscall.UTF16PtrFromString("STATIC")
	buttonCls, _ := syscall.UTF16PtrFromString("BUTTON")
	trackCls, _ := syscall.UTF16PtrFromString("msctls_trackbar32")

	darkTheme, _ := syscall.UTF16PtrFromString("DarkMode_Explorer")

	mkChild := func(cls *uint16, text string, style uintptr, x, y, w, h int, id uintptr) uintptr {
		t, _ := syscall.UTF16PtrFromString(text)
		h2, _, _ := procCreateWindowExW.Call(
			0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(t)),
			wsChild|wsVisible|style,
			uintptr(x), uintptr(y), uintptr(w), uintptr(h),
			hwnd, id, hInstance, 0,
		)
		if settingsFont != 0 {
			procSendMessageW.Call(h2, wmSetFont, settingsFont, 0)
		}
		procSetWindowTheme.Call(h2, uintptr(unsafe.Pointer(darkTheme)), 0)
		return h2
	}

	mkHeader := func(text string, x, y int) {
		t, _ := syscall.UTF16PtrFromString(text)
		h2, _, _ := procCreateWindowExW.Call(
			0, uintptr(unsafe.Pointer(staticCls)), uintptr(unsafe.Pointer(t)),
			wsChild|wsVisible|ssLeft,
			uintptr(x), uintptr(y), 200, 16,
			hwnd, 0, hInstance, 0,
		)
		if settingsFontBold != 0 {
			procSendMessageW.Call(h2, wmSetFont, settingsFontBold, 0)
		}
		headerHandles = append(headerHandles, h2)
	}

	// --- Brightness section ---
	y := 260
	mkHeader("ЯРКОСТЬ", 20, y)

	y = 278
	mkChild(staticCls, "Минимум:", ssLeft, 20, y+3, 115, 20, 0)
	hMinTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idMinTrack)
	hMinVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	y += 28
	mkChild(staticCls, "Максимум:", ssLeft, 20, y+3, 115, 20, 0)
	hMaxTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idMaxTrack)
	hMaxVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	y += 28
	mkChild(staticCls, "Тени:", ssLeft, 20, y+3, 115, 20, 0)
	hGammaLowTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idGammaLowTrack)
	hGammaLowVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	y += 28
	mkChild(staticCls, "Света:", ssLeft, 20, y+3, 115, 20, 0)
	hGammaHighTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idGammaHighTrack)
	hGammaHighVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	// --- Color temperature section ---
	y += 36
	mkHeader("ТЕМПЕРАТУРА", 20, y)

	y += 18
	mkChild(staticCls, "Тёплый:", ssLeft, 20, y+3, 115, 20, 0)
	hCctMinTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idCctMinTrack)
	hCctMinVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	y += 28
	mkChild(staticCls, "Холодный:", ssLeft, 20, y+3, 115, 20, 0)
	hCctMaxTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idCctMaxTrack)
	hCctMaxVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	y += 28
	mkChild(staticCls, "Порог CCT:", ssLeft, 20, y+3, 115, 20, 0)
	hCctDZTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idCctDZTrack)
	hCctDZVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	// --- General section ---
	y += 36
	mkHeader("ОБЩЕЕ", 20, y)

	y += 18
	mkChild(staticCls, "Порог шума:", ssLeft, 20, y+3, 115, 20, 0)
	hDeadZoneTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idDeadZoneTrack)
	hDeadZoneVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	y += 28
	mkChild(staticCls, "Плавность:", ssLeft, 20, y+3, 115, 20, 0)
	hSmoothingTrack = mkChild(trackCls, "", tbsHorz|tbsNoTicks|wsTabStop, 140, y, 270, 25, idSmoothingTrack)
	hSmoothingVal = mkChild(staticCls, "", ssLeft, 420, y+3, 60, 20, 0)

	y += 38
	mkChild(buttonCls, "Применить", bsPushButton|wsTabStop, 260, y, 100, 30, idBtnApply)
	mkChild(buttonCls, "Закрыть", bsPushButton|wsTabStop, 370, y, 100, 30, idBtnClose)

	// Set trackbar ranges: lParam = (max << 16) | min
	procSendMessageW.Call(hMinTrack, tbmSetRange, 1, uintptr(100<<16|0))
	procSendMessageW.Call(hMaxTrack, tbmSetRange, 1, uintptr(100<<16|0))
	procSendMessageW.Call(hGammaLowTrack, tbmSetRange, 1, uintptr(300<<16|10))  // 0.1 - 3.0
	procSendMessageW.Call(hGammaHighTrack, tbmSetRange, 1, uintptr(300<<16|10)) // 0.1 - 3.0
	procSendMessageW.Call(hCctMinTrack, tbmSetRange, 1, uintptr(6500<<16|2700))  // 2700K - 6500K
	procSendMessageW.Call(hCctMaxTrack, tbmSetRange, 1, uintptr(8000<<16|4000))  // 4000K - 8000K
	procSendMessageW.Call(hCctDZTrack, tbmSetRange, 1, uintptr(500<<16|50))      // 50K - 500K
	procSendMessageW.Call(hDeadZoneTrack, tbmSetRange, 1, uintptr(20<<16|1))    // 1 - 20%
	procSendMessageW.Call(hSmoothingTrack, tbmSetRange, 1, uintptr(10<<16|1))   // 1 - 10
}

func syncTrackbars() {
	procSendMessageW.Call(hMinTrack, tbmSetPos, 1, uintptr(settingsCfg.BrightnessMin))
	procSendMessageW.Call(hMaxTrack, tbmSetPos, 1, uintptr(settingsCfg.BrightnessMax))

	setGammaTrack := func(track uintptr, gamma float64) {
		pos := int(gamma * 100)
		if pos < 10 {
			pos = 10
		}
		if pos > 300 {
			pos = 300
		}
		procSendMessageW.Call(track, tbmSetPos, 1, uintptr(pos))
	}
	setGammaTrack(hGammaLowTrack, settingsCfg.GammaLow)
	setGammaTrack(hGammaHighTrack, settingsCfg.GammaHigh)

	setLabel(hMinVal, fmt.Sprintf("%d%%", settingsCfg.BrightnessMin))
	setLabel(hMaxVal, fmt.Sprintf("%d%%", settingsCfg.BrightnessMax))
	setLabel(hGammaLowVal, fmt.Sprintf("%.1f", settingsCfg.GammaLow))
	setLabel(hGammaHighVal, fmt.Sprintf("%.1f", settingsCfg.GammaHigh))

	// CCT sliders
	procSendMessageW.Call(hCctMinTrack, tbmSetPos, 1, uintptr(settingsCfg.ColorTempMin))
	procSendMessageW.Call(hCctMaxTrack, tbmSetPos, 1, uintptr(settingsCfg.ColorTempMax))
	setLabel(hCctMinVal, fmt.Sprintf("%dK", settingsCfg.ColorTempMin))
	setLabel(hCctMaxVal, fmt.Sprintf("%dK", settingsCfg.ColorTempMax))

	cctDZ := settingsCfg.ColorTempDeadZone
	if cctDZ < 50 {
		cctDZ = 50
	}
	procSendMessageW.Call(hCctDZTrack, tbmSetPos, 1, uintptr(cctDZ))
	setLabel(hCctDZVal, fmt.Sprintf("%dK", cctDZ))

	// General sliders
	dz := settingsCfg.DeadZone
	if dz < 1 {
		dz = 1
	}
	procSendMessageW.Call(hDeadZoneTrack, tbmSetPos, 1, uintptr(dz))
	setLabel(hDeadZoneVal, fmt.Sprintf("%d%%", dz))

	sm := settingsCfg.Smoothing
	if sm < 1 {
		sm = 1
	}
	procSendMessageW.Call(hSmoothingTrack, tbmSetPos, 1, uintptr(sm))
	setLabel(hSmoothingVal, fmt.Sprintf("×%d", sm))
}

func setLabel(hwnd uintptr, text string) {
	s, _ := syscall.UTF16PtrFromString(text)
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(s)))
}

func settingsWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmPaint:
		paintGraph(hwnd)
		return 0
	case wmHScroll:
		onTrackbarChange(lParam)
		return 0
	case wmCommand:
		id := int(wParam & 0xFFFF)
		notif := int((wParam >> 16) & 0xFFFF)
		if notif == bnClicked {
			switch id {
			case idBtnApply:
				saveConfig(settingsCfg)
				select {
				case configUpdateCh <- settingsCfg:
				default:
				}
			case idBtnClose:
				procDestroyWindow.Call(hwnd)
			}
		}
		return 0
	case wmCtlColorStatic:
		hdc := wParam
		isHeader := false
		for _, h := range headerHandles {
			if h == lParam {
				isHeader = true
				break
			}
		}
		if isHeader {
			procSetTextColor.Call(hdc, clrAccent)
		} else {
			procSetTextColor.Call(hdc, clrLightText)
		}
		procSetBkMode.Call(hdc, transparentBk)
		return darkBrush
	case wmTimer:
		procInvalidateRect.Call(settingsHwnd, uintptr(unsafe.Pointer(&graphArea)), 1)
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, 1)
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func onTrackbarChange(trackHandle uintptr) {
	pos, _, _ := procSendMessageW.Call(trackHandle, tbmGetPos, 0, 0)
	switch trackHandle {
	case hMinTrack:
		settingsCfg.BrightnessMin = int(pos)
		// Ensure min <= max
		if settingsCfg.BrightnessMin > settingsCfg.BrightnessMax {
			settingsCfg.BrightnessMax = settingsCfg.BrightnessMin
			procSendMessageW.Call(hMaxTrack, tbmSetPos, 1, pos)
			setLabel(hMaxVal, fmt.Sprintf("%d%%", settingsCfg.BrightnessMax))
		}
		setLabel(hMinVal, fmt.Sprintf("%d%%", int(pos)))
	case hMaxTrack:
		settingsCfg.BrightnessMax = int(pos)
		if settingsCfg.BrightnessMax < settingsCfg.BrightnessMin {
			settingsCfg.BrightnessMin = settingsCfg.BrightnessMax
			procSendMessageW.Call(hMinTrack, tbmSetPos, 1, pos)
			setLabel(hMinVal, fmt.Sprintf("%d%%", settingsCfg.BrightnessMin))
		}
		setLabel(hMaxVal, fmt.Sprintf("%d%%", int(pos)))
	case hGammaLowTrack:
		settingsCfg.GammaLow = float64(pos) / 100.0
		setLabel(hGammaLowVal, fmt.Sprintf("%.1f", settingsCfg.GammaLow))
	case hGammaHighTrack:
		settingsCfg.GammaHigh = float64(pos) / 100.0
		setLabel(hGammaHighVal, fmt.Sprintf("%.1f", settingsCfg.GammaHigh))
	case hDeadZoneTrack:
		settingsCfg.DeadZone = int(pos)
		setLabel(hDeadZoneVal, fmt.Sprintf("%d%%", int(pos)))
	case hSmoothingTrack:
		settingsCfg.Smoothing = int(pos)
		setLabel(hSmoothingVal, fmt.Sprintf("×%d", int(pos)))
	case hCctMinTrack:
		settingsCfg.ColorTempMin = int(pos)
		if settingsCfg.ColorTempMin > settingsCfg.ColorTempMax {
			settingsCfg.ColorTempMax = settingsCfg.ColorTempMin
			procSendMessageW.Call(hCctMaxTrack, tbmSetPos, 1, pos)
			setLabel(hCctMaxVal, fmt.Sprintf("%dK", int(pos)))
		}
		setLabel(hCctMinVal, fmt.Sprintf("%dK", int(pos)))
	case hCctMaxTrack:
		settingsCfg.ColorTempMax = int(pos)
		if settingsCfg.ColorTempMax < settingsCfg.ColorTempMin {
			settingsCfg.ColorTempMin = settingsCfg.ColorTempMax
			procSendMessageW.Call(hCctMinTrack, tbmSetPos, 1, pos)
			setLabel(hCctMinVal, fmt.Sprintf("%dK", int(pos)))
		}
		setLabel(hCctMaxVal, fmt.Sprintf("%dK", int(pos)))
	case hCctDZTrack:
		settingsCfg.ColorTempDeadZone = int(pos)
		setLabel(hCctDZVal, fmt.Sprintf("%dK", int(pos)))
	default:
		return
	}
	// Redraw graph
	procInvalidateRect.Call(settingsHwnd, uintptr(unsafe.Pointer(&graphArea)), 1)
}

// Coordinate mapping
func luxToX(lux float64) int32 {
	if lux <= 0 {
		return graphArea.Left
	}
	t := math.Log10(lux+1) / math.Log10(1001)
	return graphArea.Left + int32(t*float64(graphArea.Right-graphArea.Left))
}

func xToLux(x int32) float64 {
	t := float64(x-graphArea.Left) / float64(graphArea.Right-graphArea.Left)
	if t <= 0 {
		return 0
	}
	return math.Pow(10, t*math.Log10(1001)) - 1
}

func brightnessToY(b float64) int32 {
	if b < 0 {
		b = 0
	}
	if b > 100 {
		b = 100
	}
	t := b / 100.0
	return graphArea.Bottom - int32(t*float64(graphArea.Bottom-graphArea.Top))
}

func settingsCurveValue(lux float64) float64 {
	return defaultCurve(lux, settingsCfg)
}

func drawTextAt(hdc uintptr, x, y int32, text string) {
	s, _ := syscall.UTF16FromString(text)
	procTextOutW.Call(hdc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)-1))
}

func paintGraph(hwnd uintptr) {
	var ps wPAINTSTRUCT
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	gr := graphArea

	// Graph background
	bgBrush, _, _ := procCreateSolidBrush.Call(clrGraphBg)
	bgRect := wRECT{gr.Left, gr.Top, gr.Right, gr.Bottom}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&bgRect)), bgBrush)
	procDeleteObject.Call(bgBrush)

	// Grid lines
	gridPen, _, _ := procCreatePen.Call(psSolid, 1, clrGrid)
	oldPen, _, _ := procSelectObject.Call(hdc, gridPen)

	// Horizontal: brightness levels
	for _, b := range []int{0, 25, 50, 75, 100} {
		y := brightnessToY(float64(b))
		pts := []wPOINT{{gr.Left, y}, {gr.Right, y}}
		procPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 2)
	}
	// Vertical: lux levels
	for _, lux := range []float64{1, 10, 100, 1000} {
		x := luxToX(lux)
		pts := []wPOINT{{x, gr.Top}, {x, gr.Bottom}}
		procPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 2)
	}
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(gridPen)

	// Min/Max horizontal lines
	limitPen, _, _ := procCreatePen.Call(psSolid, 1, clrMinMax)
	oldPen, _, _ = procSelectObject.Call(hdc, limitPen)
	minY := brightnessToY(float64(settingsCfg.BrightnessMin))
	maxY := brightnessToY(float64(settingsCfg.BrightnessMax))
	pts := []wPOINT{{gr.Left, minY}, {gr.Right, minY}}
	procPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 2)
	pts = []wPOINT{{gr.Left, maxY}, {gr.Right, maxY}}
	procPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 2)
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(limitPen)

	// Default curve
	numPts := gr.Right - gr.Left + 1
	curvePts := make([]wPOINT, numPts)
	for i := int32(0); i < numPts; i++ {
		x := gr.Left + i
		lux := xToLux(x)
		b := settingsCurveValue(lux)
		// Clamp to min/max
		if b < float64(settingsCfg.BrightnessMin) {
			b = float64(settingsCfg.BrightnessMin)
		}
		if b > float64(settingsCfg.BrightnessMax) {
			b = float64(settingsCfg.BrightnessMax)
		}
		curvePts[i] = wPOINT{X: x, Y: brightnessToY(b)}
	}
	curvePen, _, _ := procCreatePen.Call(psSolid, 2, clrCurve)
	oldPen, _, _ = procSelectObject.Call(hdc, curvePen)
	procPolyline.Call(hdc, uintptr(unsafe.Pointer(&curvePts[0])), uintptr(numPts))
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(curvePen)

	// Calibration points
	if len(settingsCal) > 0 {
		calBrush, _, _ := procCreateSolidBrush.Call(clrCalPoint)
		calPen, _, _ := procCreatePen.Call(psSolid, 1, clrCalPoint)
		oldPen, _, _ = procSelectObject.Call(hdc, calPen)
		oldBrush, _, _ := procSelectObject.Call(hdc, calBrush)
		for _, p := range settingsCal {
			cx := luxToX(p.Lux)
			cy := brightnessToY(float64(p.Brightness))
			procEllipse.Call(hdc, uintptr(cx-4), uintptr(cy-4), uintptr(cx+5), uintptr(cy+5))
		}
		procSelectObject.Call(hdc, oldBrush)
		procSelectObject.Call(hdc, oldPen)
		procDeleteObject.Call(calPen)
		procDeleteObject.Call(calBrush)
	}

	// Live indicator crosshair — color reflects ambient CCT
	lux := getLiveLux()
	bri := float64(getLiveBrightness())
	if lux > 0 {
		cx := luxToX(lux)
		cy := brightnessToY(bri)

		if cx >= gr.Left && cx <= gr.Right && cy >= gr.Top && cy <= gr.Bottom {
			indicatorClr := cctToIndicatorColor(getLiveCCT())

			// Dashed crosshair lines
			crossPen, _, _ := procCreatePen.Call(psDash, 1, indicatorClr)
			oldPen, _, _ = procSelectObject.Call(hdc, crossPen)
			pts = []wPOINT{{cx, gr.Bottom}, {cx, cy}}
			procPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 2)
			pts = []wPOINT{{gr.Left, cy}, {cx, cy}}
			procPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 2)
			procSelectObject.Call(hdc, oldPen)
			procDeleteObject.Call(crossPen)

			// Dot
			dotBrush, _, _ := procCreateSolidBrush.Call(indicatorClr)
			dotPen, _, _ := procCreatePen.Call(psSolid, 1, indicatorClr)
			oldPen, _, _ = procSelectObject.Call(hdc, dotPen)
			oldBrush, _, _ := procSelectObject.Call(hdc, dotBrush)
			procEllipse.Call(hdc, uintptr(cx-5), uintptr(cy-5), uintptr(cx+6), uintptr(cy+6))
			procSelectObject.Call(hdc, oldBrush)
			procSelectObject.Call(hdc, oldPen)
			procDeleteObject.Call(dotPen)
			procDeleteObject.Call(dotBrush)
		}
	}

	// Axis labels (small font)
	procSetBkMode.Call(hdc, transparentBk)
	procSetTextColor.Call(hdc, clrText)
	var oldFont uintptr
	if settingsFontSmall != 0 {
		oldFont, _, _ = procSelectObject.Call(hdc, settingsFontSmall)
	}

	// Y axis: brightness %
	for _, b := range []int{0, 25, 50, 75, 100} {
		y := brightnessToY(float64(b))
		label := fmt.Sprintf("%d", b)
		if b == 100 {
			label = "100%"
		}
		drawTextAt(hdc, gr.Left-30, y-6, label)
	}
	// X axis: lux (skip 0 — already shown on Y axis)
	for _, lux := range []float64{1, 10, 100, 1000} {
		x := luxToX(lux)
		label := fmt.Sprintf("%.0f", lux)
		if lux == 1000 {
			label = "lux"
		}
		offset := int32(len(label)) * 3
		drawTextAt(hdc, x-offset, gr.Bottom+2, label)
	}

	if oldFont != 0 {
		procSelectObject.Call(hdc, oldFont)
	}
}

// cctToIndicatorColor maps ambient CCT to a COLORREF (0x00BBGGRR) for the graph indicator.
// Warm (≤3500K) = red/orange, neutral (5500K) = bright green, cool (≥7500K) = blue.
func cctToIndicatorColor(cct float64) uintptr {
	if cct <= 0 {
		return clrCrosshair // fallback green
	}
	if cct < 3000 {
		cct = 3000
	}
	if cct > 8000 {
		cct = 8000
	}

	var r, g, b uint8
	if cct <= 4500 {
		// Warm red/orange (3000K) → yellow-green (4500K)
		f := (cct - 3000) / 1500
		r = uint8(255 - 55*f)    // 255 → 200
		g = uint8(80 + 175*f)    // 80 → 255
		b = uint8(30 + 20*f)     // 30 → 50
	} else if cct <= 6000 {
		// Yellow-green (4500K) → white-green (6000K)
		f := (cct - 4500) / 1500
		r = uint8(200 - 60*f)    // 200 → 140
		g = uint8(255 - 25*f)    // 255 → 230
		b = uint8(50 + 120*f)    // 50 → 170
	} else {
		// White-green (6000K) → cool blue (8000K)
		f := (cct - 6000) / 2000
		r = uint8(140 - 80*f)    // 140 → 60
		g = uint8(230 - 100*f)   // 230 → 130
		b = uint8(170 + 85*f)    // 170 → 255
	}

	return uintptr(uint32(b)<<16 | uint32(g)<<8 | uint32(r))
}
