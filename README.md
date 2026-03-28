# als-brightness

Desktop utility for adaptive monitor brightness and color temperature via DDC/CI, driven by a USB HID ambient light sensor.

Designed to work with [als-sensor](https://github.com/pashak09/als-sensor) — an RP2040-based USB HID ambient light sensor (TCS34725), but compatible with any HID sensor that reports illuminance and color temperature through the Windows Sensor Framework.

## Features

- **Adaptive brightness** — reads ambient lux from the sensor and adjusts monitor brightness via DDC/CI (VCP 0x10)
- **Adaptive color temperature** — adjusts monitor RGB gains (VCP 0x16/0x18/0x1A) based on ambient CCT, warm light makes the screen warmer
- **Dual-gamma curve** — separate shadow/highlight gamma controls with smooth interpolation, no sharp bends
- **Gradual transitions** — configurable smoothing for MacBook-style brightness ramping (1% steps)
- **Noise dead-zone** — ignores small lux fluctuations to prevent brightness flickering
- **Settings window** — dark-themed UI with live brightness curve graph, CCT-colored indicator, and sliders for all parameters
- **Dynamic tray icon** — icon color reflects ambient color temperature, brightness reflects ambient lux
- **Calibration** — learns your preferences when you manually adjust brightness via monitor OSD
- **Safety check** — detects monitor disconnection and avoids hammering DDC/CI

## Requirements

- Windows 10/11
- Monitor with DDC/CI support
- USB HID ambient light sensor (e.g. [als-sensor](https://github.com/pashak09/als-sensor))

## Build

```bash
go build -ldflags "-H windowsgui" -o als-brightness.exe .
```

## Usage

Run `als-brightness.exe`. The utility sits in the system tray. Right-click the icon for settings, pause, calibration reset, or exit.

## Configuration

All settings are adjustable from the settings window (right-click tray icon > Настройки):

| Section | Parameter | Description |
|---------|-----------|-------------|
| Brightness | Min / Max | Brightness range (0-100%) |
| Brightness | Shadows (gamma low) | Gamma for dark ambient light |
| Brightness | Highlights (gamma high) | Gamma for bright ambient light |
| Temperature | Warm / Cool | CCT range for color adaptation (K) |
| Temperature | Dead-zone | Minimum CCT change to trigger adjustment (K) |
| General | Noise threshold | Lux dead-zone to suppress flicker (%) |
| General | Smoothness | Transition ramp speed multiplier |

Config is saved to `config.json` in the same directory.

## License

MIT
