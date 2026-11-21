// nexus-shield: opt-in CLI isolation helper. Does not run as root or change the
// host's settings. See docs/DESKTOP_SHIELD_RU.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"nexus-connect/internal/desktopshield"
	"nexus-connect/internal/workspace"
)

func usage() {
	fmt.Fprintln(os.Stderr, "NEXUS Desktop Shield 0.4 (preview)")
	fmt.Fprintln(os.Stderr, "  nexus-shield doctor")
	fmt.Fprintln(os.Stderr, "  nexus-shield workspace-prepare --source=/your/repo --output=/new/nexus-session")
	fmt.Fprintln(os.Stderr, "  nexus-shield workspace-changes --bundle=/new/nexus-session")
	fmt.Fprintln(os.Stderr, "  nexus-shield workspace-run --bundle=/new/nexus-session [--online] -- command args...")
	fmt.Fprintln(os.Stderr, "  nexus-shield launch [--online] [--workspace=/path] [--write-workspace] -- command args...")
	fmt.Fprintln(os.Stderr, "  nexus-shield windows-template [--online] [--output=shield.wsb]")
}
func fatal(e error) { fmt.Fprintln(os.Stderr, "Ошибка:", e); os.Exit(1) }
func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "doctor":
		s := desktopshield.Inspect()
		fmt.Println("ОС:", s.Platform, "\nРежим:", s.Mode, "\nСеть:", s.NetworkIsolation)
		fmt.Println("MCP:", s.MCPIsolation)
		if s.Platform == "linux" {
			fmt.Println("bubblewrap установлен:", s.LinuxBubblewrapInstalled)
		}
		for _, v := range s.Limitations {
			fmt.Println("ВНИМАНИЕ:", v)
		}
	case "windows-template":
		f := flag.NewFlagSet("windows-template", flag.ExitOnError)
		online := f.Bool("online", false, "разрешить сеть в виртуальной песочнице")
		output := f.String("output", "nexus-offline.wsb", "куда сохранить конфигурацию")
		if err := f.Parse(os.Args[2:]); err != nil {
			fatal(err)
		}
		if len(f.Args()) > 0 {
			fatal(fmt.Errorf("лишние аргументы: %s", strings.Join(f.Args(), " ")))
		}
		if err := os.WriteFile(*output, []byte(desktopshield.WindowsSandboxTemplate(*online)), 0600); err != nil {
			fatal(err)
		}
		fmt.Println("Создано:", *output, "(самостоятельно запустите .wsb в поддерживаемой редакции Windows)")
		if *online {
			fmt.Println("ВНИМАНИЕ: у песочницы свой сетевой адаптер, VPN хоста может не применяться!")
		}
	case "workspace-prepare":
		f := flag.NewFlagSet("workspace-prepare", flag.ExitOnError)
		source := f.String("source", "", "каталог проекта")
		output := f.String("output", "", "новый каталог с изолированной копией")
		if err := f.Parse(os.Args[2:]); err != nil {
			fatal(err)
		}
		if *source == "" || *output == "" || len(f.Args()) != 0 {
			fatal(fmt.Errorf("нужны --source, --output; без других аргументов"))
		}
		r, err := workspace.Prepare(*source, *output)
		if err != nil {
			fatal(err)
		}
		fmt.Printf("Подготовлено: %s; %d файлов, %d байт. Пропущено: %d\n", *output, len(r.Files), r.Bytes, len(r.Skipped))
		fmt.Println("ВНИМАНИЕ:", r.Warning)
	case "workspace-changes":
		f := flag.NewFlagSet("workspace-changes", flag.ExitOnError)
		bundle := f.String("bundle", "", "подготовленная папка")
		if err := f.Parse(os.Args[2:]); err != nil {
			fatal(err)
		}
		if *bundle == "" || len(f.Args()) != 0 {
			fatal(fmt.Errorf("укажите --bundle"))
		}
		changes, err := workspace.Changes(*bundle)
		if err != nil {
			fatal(err)
		}
		if len(changes) == 0 {
			fmt.Println("Изменений нет")
		}
		for _, change := range changes {
			fmt.Printf("%s: %s\n", change.Kind, change.Path)
		}
		fmt.Println("Файлы НЕ копируются обратно автоматически: проверьте diff, затем переносите осознанно.")
	case "workspace-run":
		if runtime.GOOS != "linux" {
			fatal(fmt.Errorf("этот запуск пока доступен только на Linux; на Windows/macOS нужна отдельная VM"))
		}
		if os.Geteuid() == 0 {
			fatal(fmt.Errorf("не запускайте от root"))
		}
		f := flag.NewFlagSet("workspace-run", flag.ExitOnError)
		bundle := f.String("bundle", "", "подготовленная папка")
		online := f.Bool("online", false, "разрешить исходящий трафик через сеть хоста, НЕ защита местоположения")
		if err := f.Parse(os.Args[2:]); err != nil {
			fatal(err)
		}
		sep := false
		for _, a := range os.Args[2:] {
			if a == "--" {
				sep = true
				break
			}
		}
		if *bundle == "" || !sep || len(f.Args()) == 0 {
			fatal(fmt.Errorf("нужны --bundle и -- команда"))
		}
		if _, err := exec.LookPath("bwrap"); err != nil {
			fatal(fmt.Errorf("установите bubblewrap: %w", err))
		}
		project, privateHome, err := workspace.ValidateBundle(*bundle)
		if err != nil {
			fatal(err)
		}
		args, err := desktopshield.BuildLinuxArgs(desktopshield.LaunchOptions{Online: *online, Workspace: project, WriteWorkspace: true, IsolatedHome: privateHome, Command: f.Args()})
		if err != nil {
			fatal(err)
		}
		if *online {
			fmt.Fprintln(os.Stderr, "ВНИМАНИЕ: сеть хоста и его IP видны удалённым серверам; VPN/утечки НЕ проверены")
		}
		cmd := exec.Command("bwrap", args...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				os.Exit(ee.ExitCode())
			}
			fatal(err)
		}
	case "launch":
		if runtime.GOOS != "linux" {
			fatal(fmt.Errorf("запуск процессов сейчас поддерживается только в Linux; на Windows нужен Windows Sandbox, на Mac отдельная VM"))
		}
		if os.Geteuid() == 0 {
			fatal(fmt.Errorf("запускайте песочницу обычным пользователем, не через sudo/root"))
		}
		f := flag.NewFlagSet("launch", flag.ExitOnError)
		online := f.Bool("online", false, "наследовать сеть хоста (ВАЖНО: не скрывает IP)")
		workspace := f.String("workspace", "", "одна папка проекта, доступная по /workspace")
		write := f.Bool("write-workspace", false, "позволить запись в явно выбранную папку")
		if err := f.Parse(os.Args[2:]); err != nil {
			fatal(err)
		}
		// Require explicit `--` separator before untrusted command parameters.
		original := os.Args[2:]
		separator := false
		for _, v := range original {
			if v == "--" {
				separator = true
				break
			}
		}
		if !separator {
			fatal(fmt.Errorf("укажите -- перед запускаемой командой"))
		}
		if _, err := exec.LookPath("bwrap"); err != nil {
			fatal(fmt.Errorf("bubblewrap отсутствует: %w", err))
		}
		args, err := desktopshield.BuildLinuxArgs(desktopshield.LaunchOptions{Online: *online, Workspace: *workspace, WriteWorkspace: *write, Command: f.Args()})
		if err != nil {
			fatal(err)
		}
		fmt.Fprintln(os.Stderr, "NEXUS: изолированный процесс; сеть:", map[bool]string{true: "разрешена (сеть хоста)", false: "выключена"}[*online])
		cmd := exec.Command("bwrap", args...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		// Do not mutate the host's network, permissions or filesystem.
		if err := cmd.Run(); err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				os.Exit(ee.ExitCode())
			}
			fatal(err)
		}
	default:
		usage()
		os.Exit(2)
	}
}
