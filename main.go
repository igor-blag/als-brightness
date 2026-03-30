package main

import (
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-ole/go-ole"
)

func main() {
	// Handle install/uninstall flags
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-install", "--install":
			doInstall()
			return
		case "-uninstall", "--uninstall":
			doUninstall()
			return
		}
	}

	// Log to file for diagnostics
	logFile, err := os.OpenFile(filepath.Join(exeDir(), "als-brightness.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err == nil {
		log.SetOutput(logFile)
		defer logFile.Close()
	}
	log.Println("Starting ALS Brightness")

	ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	defer ole.CoUninitialize()

	// Start sensor loop in background, tray on main thread
	go sensorLoop()
	setupTray()
}

func sensorLoop() {
	<-trayReady

	ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)

	cfg := loadConfig()
	cal := loadCalibration()

	data, err := readSensorData()
	if err != nil {
		log.Printf("Sensor error: %v", err)
		updateTrayTooltip(0, 0, 0, false)
		return
	}
	log.Printf("Sensor OK, lux=%.1f cct=%.0f", data.Lux, data.ColorTemp)

	monitors, err := getMonitors()
	if err != nil {
		log.Printf("Monitor error: %v", err)
		updateTrayTooltip(0, 0, 0, false)
		return
	}
	log.Printf("Found %d DDC/CI monitor(s)", len(monitors))

	hasColorMonitor := false
	for _, m := range monitors {
		if m.supportsColor {
			hasColorMonitor = true
			break
		}
	}
	if !hasColorMonitor {
		log.Println("No monitors support RGB gain control — color temperature disabled")
	}

	var (
		lastBrightness int     = -1
		lastTargetCCT  int     = -1
		smoothLux      float64 = data.Lux
		smoothCCT      float64 = data.ColorTemp
		paused         bool
		lastSetTime    time.Time
		safetyPending  bool
		mu             sync.Mutex
	)

	// Calibration detection goroutine
	calTicker := time.NewTicker(time.Duration(cfg.CalibrationDetectIntervalSec) * time.Second)
	defer calTicker.Stop()

	go func() {
		for {
			select {
			case <-trayQuitCh:
				return
			case <-calTicker.C:
				if paused || len(monitors) == 0 {
					continue
				}
				mu.Lock()
				sinceSet := time.Since(lastSetTime)
				currentSmooth := smoothLux
				lastSet := lastBrightness
				mu.Unlock()

				if sinceSet < time.Duration(cfg.CalibrationDetectCooldownSec)*time.Second {
					continue
				}

				actual, err := getBrightness(monitors[0].physical)
				if err != nil {
					continue
				}

				if lastSet >= 0 && int(math.Abs(float64(actual-lastSet))) > 2 {
					log.Printf("Calibration: user adjusted %d -> %d at lux=%.1f", lastSet, actual, currentSmooth)
					cal.AddPoint(currentSmooth, actual)
					cal.Save()
					mu.Lock()
					lastBrightness = actual
					mu.Unlock()
					updateTrayTooltip(currentSmooth, actual, smoothCCT, paused)
				}
			case <-trayResetCal:
				cal.Reset()
				cal.Save()
				log.Println("Calibration reset")
			}
		}
	}()

	ticker := time.NewTicker(time.Duration(cfg.PollIntervalMs) * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-trayQuitCh:
			return
		case <-trayPauseCh:
			paused = !paused
			updateTrayTooltip(smoothLux, lastBrightness, smoothCCT, paused)
			continue
		case <-traySettingsCh:
			openSettings(cfg, cal)
			continue
		case newCfg := <-configUpdateCh:
			cfg = newCfg
			log.Printf("Config updated: min=%d max=%d gammaLow=%.2f gammaHigh=%.2f", cfg.BrightnessMin, cfg.BrightnessMax, cfg.GammaLow, cfg.GammaHigh)
			continue
		case <-ticker.C:
		}

		if paused {
			continue
		}

		data, err := readSensorData()
		if err != nil {
			continue
		}

		mu.Lock()
		smoothLux = smoothLuxValue(smoothLux, data.Lux, cfg)
		target := luxToBrightness(smoothLux, cfg, cal)
		setLiveLux(smoothLux)

		// Smooth CCT (only if sensor reports it)
		if data.ColorTemp > 0 {
			if smoothCCT <= 0 {
				smoothCCT = data.ColorTemp
			} else {
				smoothCCT = smoothLuxValue(smoothCCT, data.ColorTemp, cfg)
			}
			setLiveCCT(smoothCCT)
		}

		// Dead-zone: skip brightness change if below threshold
		dz := cfg.DeadZone
		if dz < 1 {
			dz = 1
		}
		brightnessChanged := lastBrightness < 0 || int(math.Abs(float64(target-lastBrightness))) >= dz

		// Safety check for low brightness
		if brightnessChanged && target < cfg.SafetyThreshold && lastBrightness >= cfg.SafetyThreshold && !safetyPending {
			safetyPending = true
			prev := lastBrightness
			mu.Unlock()

			for _, mon := range monitors {
				setBrightness(mon.physical, target)
			}

			confirmed := confirmLowBrightness(target, cfg.SafetyTimeoutSec)
			mu.Lock()
			if confirmed {
				lastBrightness = target
			} else {
				for _, mon := range monitors {
					setBrightness(mon.physical, prev)
				}
				lastBrightness = prev
				smoothLux = float64(cfg.SafetyThreshold + 1)
			}
			lastSetTime = time.Now()
			safetyPending = false
			mu.Unlock()
			updateTrayTooltip(smoothLux, lastBrightness, smoothCCT, paused)
			continue
		}

		// Apply brightness (with gradual ramping)
		if brightnessChanged {
			log.Printf("lux=%.1f smooth=%.1f -> brightness=%d%%", data.Lux, smoothLux, target)
			for _, mon := range monitors {
				if err := rampBrightness(mon.physical, lastBrightness, target, cfg.Smoothing); err != nil {
					log.Printf("DDC/CI error: %v", err)
				}
			}
			lastBrightness = target
			setLiveBrightness(target)
			lastSetTime = time.Now()
		}

		// Apply color temperature
		if hasColorMonitor && smoothCCT > 0 {
			targetCCT := ambientToTargetCCT(smoothCCT, cfg.ColorTempMin, cfg.ColorTempMax)
			// Dead-zone: skip if CCT change below threshold
			cctDZ := cfg.ColorTempDeadZone
			if cctDZ < 50 {
				cctDZ = 50
			}
			if lastTargetCCT < 0 || int(math.Abs(float64(targetCCT-lastTargetCCT))) >= cctDZ {
				log.Printf("cct=%.0f -> target=%dK", smoothCCT, targetCCT)
				for _, mon := range monitors {
					if mon.supportsColor {
						r, g, b := cctToRGBGains(targetCCT, mon.nativeGain)
						log.Printf("  %s: gains=(%d,%d,%d) native=%d", mon.name, r, g, b, mon.nativeGain)
						if err := setColorGains(mon.physical, r, g, b); err != nil {
							log.Printf("RGB gain error: %v", err)
						}
					}
				}
				lastTargetCCT = targetCCT
			}
		}

		mu.Unlock()

		updateTrayTooltip(smoothLux, lastBrightness, smoothCCT, paused)

		// Update tray icon color based on ambient CCT and lux
		luxNorm := smoothLux / 200.0 // 0→1 over 0→200 lux range
		if luxNorm > 1 {
			luxNorm = 1
		}
		cctIcon := int(smoothCCT)
		if cctIcon <= 0 {
			cctIcon = 6500
		}
		updateTrayIcon(cctIcon, luxNorm)
	}
}
