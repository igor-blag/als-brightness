package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const (
	registryKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	registryName = "ALSBrightness"
)

func installDir() string {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		local = filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Local")
	}
	return filepath.Join(local, "als-brightness")
}

func installedExe() string {
	return filepath.Join(installDir(), "als-brightness.exe")
}

func isAutoStartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, registryKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(registryName)
	return err == nil
}

func setAutoStart(enable bool) error {
	if enable {
		exe := installedExe()
		// If not installed yet, use current exe path
		if _, err := os.Stat(exe); err != nil {
			exe, _ = os.Executable()
		}
		k, _, err := registry.CreateKey(registry.CURRENT_USER, registryKey, registry.SET_VALUE)
		if err != nil {
			return fmt.Errorf("open registry: %v", err)
		}
		defer k.Close()
		return k.SetStringValue(registryName, `"`+exe+`"`)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, registryKey, registry.SET_VALUE)
	if err != nil {
		return nil // key doesn't exist, nothing to remove
	}
	defer k.Close()
	k.DeleteValue(registryName)
	return nil
}

func doInstall() {
	dst := installDir()
	if err := os.MkdirAll(dst, 0755); err != nil {
		fmt.Printf("Failed to create %s: %v\n", dst, err)
		os.Exit(1)
	}

	// Copy exe
	src, _ := os.Executable()
	if err := copyFile(src, filepath.Join(dst, "als-brightness.exe")); err != nil {
		fmt.Printf("Failed to copy exe: %v\n", err)
		os.Exit(1)
	}

	// Create default config if not exists
	cfgPath := filepath.Join(dst, "config.json")
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		data, _ := json.MarshalIndent(defaultConfig, "", "  ")
		os.WriteFile(cfgPath, data, 0644)
	}

	// Enable auto-start
	if err := setAutoStart(true); err != nil {
		fmt.Printf("Failed to set auto-start: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Installed to %s\n", dst)
	fmt.Println("Auto-start enabled")
}

func doUninstall() {
	setAutoStart(false)
	fmt.Println("Auto-start removed")

	dst := installDir()
	if err := os.RemoveAll(dst); err != nil {
		fmt.Printf("Note: could not remove %s: %v\n", dst, err)
		fmt.Println("You may need to close the program first and delete the folder manually")
	} else {
		fmt.Printf("Removed %s\n", dst)
	}
}

func copyFile(src, dst string) error {
	// Don't copy over ourselves
	srcAbs, _ := filepath.Abs(src)
	dstAbs, _ := filepath.Abs(dst)
	if srcAbs == dstAbs {
		return nil
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}
