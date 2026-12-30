package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func runService(args []string) {
	if len(args) == 0 {
		log.Fatal("[FATAL] usage: CFmcp service <install|uninstall|status> [flags]")
	}
	action := args[0]
	fs := flag.NewFlagSet("service "+action, flag.ExitOnError)
	name := fs.String("name", "cfmcp", "Service identifier")
	workDir := fs.String("dir", ".", "Directory containing .env (working directory)")
	dryRun := fs.Bool("dry-run", false, "Print generated service config/commands without modifying the system")
	_ = fs.Parse(args[1:])

	exe, err := os.Executable()
	if err != nil {
		log.Fatalf("[FATAL] resolve executable: %v", err)
	}
	absDir, err := filepath.Abs(*workDir)
	if err != nil {
		log.Fatalf("[FATAL] resolve working dir: %v", err)
	}

	platform := detectServicePlatform()
	switch action {
	case "install":
		installService(platform, *name, exe, absDir, *dryRun)
	case "uninstall":
		uninstallService(platform, *name, *dryRun)
	case "status":
		statusService(platform, *name)
	default:
		log.Fatalf("[FATAL] unknown service action %q (expected install, uninstall, or status)", action)
	}
}

func detectServicePlatform() string {
	if runtime.GOOS == "android" {
		return "runit"
	}
	if _, err := os.Stat("/data/data/com.termux/files/usr/var/service"); err == nil {
		return "runit"
	}
	return runtime.GOOS
}

func installService(platform, name, exe, workDir string, dryRun bool) {
	switch platform {
	case "runit":
		home, _ := os.UserHomeDir()
		prefix := os.Getenv("PREFIX")
		if prefix == "" {
			prefix = "/data/data/com.termux/files/usr"
		}
		svDir := filepath.Join(home, "sv", name)
		linkPath := filepath.Join(prefix, "var", "service", name)
		runScript := fmt.Sprintf(`#!/data/data/com.termux/files/usr/bin/sh
exec 2>&1
export HOME=%s
export PREFIX=%s
export PATH="$PREFIX/bin:/system/bin:$PATH"
cd %s
if [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi
exec %s
`, home, prefix, workDir, exe)
		logScript := "#!/data/data/com.termux/files/usr/bin/sh\nexec svlogd -tt \"$PREFIX/var/log/sv/" + name + "\"\n"
		if dryRun {
			fmt.Printf("[dry-run] would write %s/run:\n%s\n[dry-run] would symlink %s -> %s\n", svDir, runScript, linkPath, svDir)
			return
		}
		if err := os.MkdirAll(filepath.Join(svDir, "log"), 0700); err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		_ = os.MkdirAll(filepath.Join(prefix, "var", "log", "sv", name), 0700)
		if err := os.WriteFile(filepath.Join(svDir, "run"), []byte(strings.ReplaceAll(runScript, "\r\n", "\n")), 0700); err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		if err := os.WriteFile(filepath.Join(svDir, "log", "run"), []byte(logScript), 0700); err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		_ = os.Remove(linkPath)
		if err := os.Symlink(svDir, linkPath); err != nil {
			log.Fatalf("[FATAL] symlink %s: %v", linkPath, err)
		}
		fmt.Printf("Installed Termux runit service %q at %s\n", name, linkPath)

	case "linux":
		home, _ := os.UserHomeDir()
		unitDir := filepath.Join(home, ".config", "systemd", "user")
		unitPath := filepath.Join(unitDir, name+".service")
		unit := fmt.Sprintf(`[Unit]
Description=CFmcp Remote MCP Server (%s)
After=network-online.target

[Service]
Type=simple
WorkingDirectory=%s
ExecStart=%s
Restart=always
RestartSec=3

[Install]
WantedBy=default.target
`, name, workDir, exe)
		if dryRun {
			fmt.Printf("[dry-run] would write %s:\n%s\n[dry-run] would run systemctl --user daemon-reload && systemctl --user enable --now %s\n", unitPath, unit, name)
			return
		}
		if err := os.MkdirAll(unitDir, 0755); err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		if err := os.WriteFile(unitPath, []byte(unit), 0644); err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		runQuiet("systemctl", "--user", "daemon-reload")
		runQuiet("systemctl", "--user", "enable", "--now", name+".service")
		fmt.Printf("Installed systemd user service %s\n", unitPath)

	case "darwin":
		home, _ := os.UserHomeDir()
		label := "com.syntheticlight." + name
		plistPath := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string></array>
  <key>WorkingDirectory</key><string>%s</string>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
</dict></plist>
`, label, exe, workDir)
		if dryRun {
			fmt.Printf("[dry-run] would write %s:\n%s\n", plistPath, plist)
			return
		}
		if err := os.MkdirAll(filepath.Dir(plistPath), 0755); err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		if err := os.WriteFile(plistPath, []byte(plist), 0644); err != nil {
			log.Fatalf("[FATAL] %v", err)
		}
		runQuiet("launchctl", "load", "-w", plistPath)
		fmt.Printf("Installed launchd agent %s\n", plistPath)

	case "windows":
		taskName := "CFmcp-" + name
		psCmd := fmt.Sprintf(`$a = New-ScheduledTaskAction -Execute '%s' -WorkingDirectory '%s'; $t = New-ScheduledTaskTrigger -AtStartup; $p = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest; $s = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -MultipleInstances IgnoreNew -ExecutionTimeLimit (New-TimeSpan -Seconds 0); Register-ScheduledTask -TaskName '%s' -Action $a -Trigger $t -Principal $p -Settings $s -Force | Out-Null; Start-ScheduledTask -TaskName '%s'`, exe, workDir, taskName, taskName)
		if dryRun {
			fmt.Printf("[dry-run] would run PowerShell:\n%s\n", psCmd)
			return
		}
		cmd := exec.Command("powershell.exe", "-NoProfile", "-Command", psCmd)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			log.Fatalf("[FATAL] register Windows scheduled task: %v", err)
		}
		fmt.Printf("Installed Windows Scheduled Task %q\n", taskName)

	default:
		log.Fatalf("[FATAL] unsupported platform %q", platform)
	}
}

func uninstallService(platform, name string, dryRun bool) {
	switch platform {
	case "runit":
		prefix := os.Getenv("PREFIX")
		if prefix == "" {
			prefix = "/data/data/com.termux/files/usr"
		}
		linkPath := filepath.Join(prefix, "var", "service", name)
		if dryRun {
			fmt.Printf("[dry-run] would remove %s\n", linkPath)
			return
		}
		_ = os.Remove(linkPath)
		fmt.Printf("Removed runit service link %s\n", linkPath)
	case "linux":
		if dryRun {
			fmt.Printf("[dry-run] would disable/remove systemd user service %s.service\n", name)
			return
		}
		runQuiet("systemctl", "--user", "disable", "--now", name+".service")
		home, _ := os.UserHomeDir()
		_ = os.Remove(filepath.Join(home, ".config", "systemd", "user", name+".service"))
		runQuiet("systemctl", "--user", "daemon-reload")
		fmt.Printf("Uninstalled systemd user service %s.service\n", name)
	case "darwin":
		home, _ := os.UserHomeDir()
		plistPath := filepath.Join(home, "Library", "LaunchAgents", "com.syntheticlight."+name+".plist")
		if dryRun {
			fmt.Printf("[dry-run] would unload/remove %s\n", plistPath)
			return
		}
		runQuiet("launchctl", "unload", "-w", plistPath)
		_ = os.Remove(plistPath)
		fmt.Printf("Uninstalled launchd agent %s\n", plistPath)
	case "windows":
		taskName := "CFmcp-" + name
		if dryRun {
			fmt.Printf("[dry-run] would unregister Windows Scheduled Task %q\n", taskName)
			return
		}
		runQuiet("powershell.exe", "-NoProfile", "-Command", fmt.Sprintf(`Unregister-ScheduledTask -TaskName '%s' -Confirm:$false`, taskName))
		fmt.Printf("Uninstalled Windows Scheduled Task %q\n", taskName)
	}
}

func statusService(platform, name string) {
	switch platform {
	case "runit":
		runQuiet("sv", "status", name)
	case "linux":
		runQuiet("systemctl", "--user", "status", name+".service")
	case "darwin":
		runQuiet("launchctl", "list", "com.syntheticlight."+name)
	case "windows":
		runQuiet("powershell.exe", "-NoProfile", "-Command", fmt.Sprintf(`Get-ScheduledTask -TaskName 'CFmcp-%s' | Select-Object TaskName,State`, name))
	}
}

func runQuiet(bin string, args ...string) {
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	_ = cmd.Run()
}
