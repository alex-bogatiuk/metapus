// Command metapus-agent runs independently of the Metapus API server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/kardianos/service"
	"golang.org/x/term"

	"github.com/alex-bogatiuk/metapus/internal/agent"
	"github.com/alex-bogatiuk/metapus/internal/agent/emulator"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("метод запуска: pair, status, rotate, console, service, service-name, install, start, stop, uninstall, probe, version")
	}
	if args[0] == "version" {
		fmt.Println(agent.Version)
		return nil
	}
	flags := flag.NewFlagSet("metapus-agent", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	origin := flags.String("server", "", "HTTPS origin")
	tenant := flags.String("tenant", "", "tenant UUID")
	pairing := flags.String("pairing", "", "pairing UUID")
	simulated := flags.Bool("emulator", false, "use only virtual devices")
	spool := flags.String("spool", "", "probe output directory")
	fault := flags.String("fault", "", "probe fault mode")
	delay := flags.Duration("delay", 0, "probe latency")
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return errors.New("проверьте параметры агента")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if args[0] == "probe" {
		return probe(ctx, *spool, *fault, *delay)
	}
	tid, err := id.Parse(*tenant)
	if err != nil {
		return errors.New("укажите UUID тенанта")
	}
	api, err := agent.NewClient(*origin, tid, nil)
	if err != nil {
		return err
	}
	defer api.Close()
	if *fault != "" || *spool != "" || *delay != 0 {
		return errors.New("сбои эмулятора доступны только в probe")
	}
	if args[0] == "service-name" {
		fmt.Println(serviceName(api))
		return nil
	}
	if args[0] == "service" || args[0] == "install" || args[0] == "start" || args[0] == "stop" || args[0] == "uninstall" {
		return managed(ctx, args[0], api, *origin, tid, *simulated)
	}
	return exclusive(ctx, api, args[0], *pairing, *simulated)
}

func exclusive(ctx context.Context, api *agent.Client, action, pair string, simulate bool) error {
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "metapus-agent", api.Account())
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(dir, "instance.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("экземпляр агента уже запущен")
	}
	defer func() { _ = lock.Unlock() }()
	vault := agent.OSSecrets{}
	switch action {
	case "status":
		check, err := api.Status(ctx, vault)
		return showCheck(check, err)
	case "pair":
		uid, err := id.Parse(pair)
		if err != nil {
			return errors.New("укажите ID заявки")
		}
		var raw []byte
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprint(os.Stderr, "Одноразовый код > ")
			raw, err = term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
		} else {
			raw, err = io.ReadAll(io.LimitReader(os.Stdin, 64))
		}
		if err != nil {
			return errors.New("не удалось прочитать код")
		}
		check, err := api.Pair(ctx, vault, uid, strings.TrimSpace(string(raw)))
		return showCheck(check, err)
	case "rotate":
		return api.Rotate(ctx, vault)
	case "console", "service":
		if !simulate {
			return errors.New("драйвер не выбран, для стенда укажите -emulator")
		}
		key, err := api.InstallationKey(vault)
		if err != nil {
			return err
		}
		bench := emulator.New(filepath.Join(dir, "emulator", key), key, emulator.Mode{})
		runner := agent.Runtime{StateDir: dir, API: api, Secrets: vault, Adapters: []agent.Adapter{bench}}
		if action == "console" {
			runner.Report = func(s string) { fmt.Println(s) }
		}
		return runner.Run(ctx)
	default:
		return errors.New("неизвестная команда агента")
	}
}

func showCheck(check string, err error) error {
	if errors.Is(err, agent.ErrPending) {
		fmt.Println("Сверьте с администратором", check)
		return nil
	}
	if err == nil {
		fmt.Println("Установка подтверждена", check)
	}
	return err
}

type program struct {
	run    func(context.Context) error
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func (p *program) Start(_ service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	go func() { defer close(p.done); p.err = p.run(ctx) }()
	return nil
}

func (p *program) Stop(_ service.Service) error {
	p.cancel()
	<-p.done
	if errors.Is(p.err, context.Canceled) {
		return nil
	}
	return p.err
}

func serviceName(api *agent.Client) string { return "metapus-agent-" + api.Account()[:16] }

func managed(ctx context.Context, action string, api *agent.Client, origin string, tid id.ID, simulate bool) error {
	if runtime.GOOS == "windows" && action == "install" {
		return errors.New("зарегистрируйте службу под учётной записью владельца привязки")
	}
	if !simulate && (action == "install" || action == "service") {
		return errors.New("для стенда укажите -emulator")
	}
	proc := &program{done: make(chan struct{}), run: func(ctx context.Context) error { return exclusive(ctx, api, "service", "", simulate) }}
	cfg := &service.Config{Name: serviceName(api), DisplayName: "Metapus Agent",
		Arguments: []string{"service", "-server", origin, "-tenant", tid.String(), "-emulator"},
		Option: service.KeyValue{"UserService": true, "RunAtLoad": true, "RunWait": func() {
			select {
			case <-ctx.Done():
			case <-proc.done:
			}
		}}}
	svc, err := service.New(proc, cfg)
	if err != nil {
		return err
	}
	if action == "service" {
		return svc.Run()
	}
	return service.Control(svc, action)
}

func probe(ctx context.Context, dir, fault string, delay time.Duration) error {
	if dir == "" || delay < 0 {
		return errors.New("укажите каталог счётчика -spool и допустимую задержку")
	}
	mode := emulator.Mode{Delay: delay}
	switch fault {
	case "":
	case "refuse":
		mode.Refuse = true
	case "disconnect":
		mode.Disconnect = true
	case "lost-reply":
		mode.LostReply = true
	default:
		return errors.New("неизвестный режим эмулятора")
	}
	bench := emulator.New(dir, "probe", mode)
	targets, err := agent.Discover(ctx, []agent.Adapter{bench})
	if err != nil {
		return err
	}
	dispatcher := agent.NewDispatcher(2)
	var callErr error
	for _, target := range targets {
		if target.Discovery().Adapter == p.EmulatedPrinter {
			_, callErr = dispatcher.Print(ctx, target, p.Label{Template: "test", Caption: "Проба"})
		}
	}
	n, err := bench.Entries()
	if err != nil {
		return err
	}
	outcome := "accepted"
	if callErr != nil {
		outcome = callErr.Error()
	}
	data, err := json.Marshal(struct {
		Devices int    `json:"devices"`
		Actions int    `json:"actions"`
		Outcome string `json:"outcome"`
	}{len(targets), n, outcome})
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return callErr
}
