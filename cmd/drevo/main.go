package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vladtrc/drevo/internal/archive"
	"github.com/vladtrc/drevo/internal/httpapi"
	"github.com/vladtrc/drevo/internal/webui"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(0)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "-h", "--help", "help":
		printUsage()
		return
	case "serve":
		err = runServe(args)
	case "check":
		err = runCheck(args)
	case "build":
		err = runBuild(args)
	case "init":
		err = runInit(args)
	case "import":
		err = runImport(args)
	case "zip":
		err = runZip(args)
	case "stats":
		err = runStats(args)
	case "find":
		err = runFind(args)
	case "show":
		err = runShow(args)
	default:
		fmt.Fprintf(os.Stderr, "Неизвестная команда: %s\n\n", cmd)
		printUsage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`drevo — локальный генеалогический архив (Go + SolidJS + YAML)

Команды:
  drevo serve  [--addr 127.0.0.1:8080] [--public] [--bloodline]  Запустить локальный сервер SolidJS
  drevo build  [--public] [--bloodline] [--gedcom-only]          Собрать оффлайн site/index.html и family.ged
  drevo check                                                    Проверить схему, связи, SHA-256 и хронологию
  drevo init   [--non-interactive --name "..." --branches "..."] Очистить демо и создать свой архив
  drevo import <file.ged> [--clear-demo] [--proband-name "..."]  Импортировать GEDCOM 5.5.1 в people/
  drevo zip    [--out family-archive.zip]                        Собрать переносимый ZIP из Git HEAD (< 50 МБ)
  drevo stats                                                    Посчитать карточки, статусы и документы
  drevo find   <запрос...>                                       Найти персону по ФИО, варианту или ID
  drevo show   <id>                                              Показать YAML-карточку по ID
`)
}

func getRoot(dir string) string {
	if dir != "" {
		return dir
	}
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

func runServe(args []string) error {
	fsFlags := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fsFlags.String("addr", "127.0.0.1:8080", "адрес HTTP-сервера")
	root := fsFlags.String("dir", "", "корневая папка архива")
	pub := fsFlags.Bool("public", false, "скрыть данные живых и неперепубликуемые сканы")
	bl := fsFlags.Bool("bloodline", false, "показать только кровный род")
	_ = fsFlags.Parse(args)

	r := getRoot(*root)
	a, err := archive.Load(r)
	if err != nil {
		return err
	}
	vr := archive.Validate(a, false, 0)
	if !vr.OK() {
		fmt.Fprintf(os.Stderr, "Внимание: найдено %d ошибок валидации (запустите drevo check)\n", len(vr.Errors))
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	srv := &http.Server{
		Addr: *addr,
		Handler: httpapi.NewRouter(httpapi.ServerOptions{
			Root:          r,
			PublicOnly:    *pub,
			BloodlineOnly: *bl,
			Logger:        logger,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		fmt.Printf("drevo запущен: http://%s (архив: %s)\n", *addr, r)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

func runCheck(args []string) error {
	fsFlags := flag.NewFlagSet("check", flag.ExitOnError)
	root := fsFlags.String("dir", "", "корневая папка архива")
	skipSHA := fsFlags.Bool("no-sha", false, "пропустить проверку SHA-256")
	_ = fsFlags.Parse(args)

	a, err := archive.Load(getRoot(*root))
	if err != nil {
		return err
	}
	vr := archive.Validate(a, !*skipSHA, 0)

	famsMap := map[string]bool{}
	for _, rel := range a.PersonDirs {
		parts := strings.Split(rel, "/")
		if len(parts) >= 2 {
			famsMap[parts[1]] = true
		}
	}
	fams := make([]string, 0, len(famsMap))
	for f := range famsMap {
		fams = append(fams, f)
	}
	sort.Strings(fams)

	fmt.Printf("Validated %d people across %d surname folders (%s) + %d unclassified docs.\n",
		len(a.People), len(fams), strings.Join(fams, ", "), len(a.Unclassified.Docs))
	fmt.Printf("Errors: %d | Warnings: %d\n", len(vr.Errors), len(vr.Warnings))
	for _, w := range vr.Warnings {
		fmt.Println("  WARN:", w)
	}
	for _, e := range vr.Errors {
		fmt.Println("  ERROR:", e)
	}
	if !vr.OK() {
		return fmt.Errorf("validation failed with %d errors", len(vr.Errors))
	}
	return nil
}

func runBuild(args []string) error {
	fsFlags := flag.NewFlagSet("build", flag.ExitOnError)
	root := fsFlags.String("dir", "", "корневая папка архива")
	pub := fsFlags.Bool("public", false, "скрыть данные живых и неперепубликуемые сканы")
	bl := fsFlags.Bool("bloodline", false, "включить только кровный род")
	gedOnly := fsFlags.Bool("gedcom-only", false, "пересобрать только family.ged")
	_ = fsFlags.Parse(args)

	a, err := archive.Load(getRoot(*root))
	if err != nil {
		return err
	}
	vr := archive.Validate(a, true, 0)
	if !vr.OK() {
		for _, e := range vr.Errors {
			fmt.Fprintln(os.Stderr, "  ERROR:", e)
		}
		return fmt.Errorf("abort: %d validation errors (run drevo check)", len(vr.Errors))
	}

	var uiHTML []byte
	if !*gedOnly {
		uiHTML, err = fs.ReadFile(webui.Dist, "dist/index.html")
		if err != nil {
			return fmt.Errorf("embedded SolidJS UI missing (run make build-web): %w", err)
		}
	}

	res, err := archive.BuildOffline(a, uiHTML, *pub, *bl, *gedOnly)
	if err != nil {
		return err
	}
	modeTag := ""
	if *pub {
		modeTag = " [PUBLIC]"
	}
	if *gedOnly {
		fmt.Printf("BUILD COMPLETE%s: family.ged (INDI=%d, FAM=%d)\n", modeTag, res.GedIndis, res.GedFams)
		return nil
	}
	fmt.Printf("BUILD COMPLETE%s: site/index.html (total=%d, direct=%d, blood=%d, records=%d), family.ged (INDI=%d, FAM=%d)\n",
		modeTag, res.Counts.Total, res.Counts.Direct, res.Counts.Blood, res.Counts.Records, res.GedIndis, res.GedFams)
	return nil
}

func runInit(args []string) error {
	fsFlags := flag.NewFlagSet("init", flag.ExitOnError)
	root := fsFlags.String("dir", "", "корневая папка архива")
	nonInt := fsFlags.Bool("non-interactive", false, "не задавать вопросы, взять параметры из флагов")
	title := fsFlags.String("title", "", "название архива")
	name := fsFlags.String("name", "", "ФИО пробанда")
	sex := fsFlags.String("sex", "M", "пол (M/F/U)")
	year := fsFlags.Int("year", 0, "год рождения пробанда")
	place := fsFlags.String("place", "", "место рождения")
	branchesStr := fsFlags.String("branches", "", "ветви через запятую")
	noBuild := fsFlags.Bool("no-build", false, "не пересобирать сайт сразу")
	_ = fsFlags.Parse(args)

	r := getRoot(*root)
	var opts archive.InitOptions

	if *nonInt {
		if strings.TrimSpace(*name) == "" {
			return fmt.Errorf("для --non-interactive укажите --name 'Фамилия Имя Отчество'")
		}
		opts = archive.InitOptions{
			Title:        *title,
			ProbandFull:  *name,
			ProbandSex:   strings.ToUpper(*sex),
			ProbandYear:  *year,
			ProbandPlace: *place,
		}
		for _, b := range strings.Split(*branchesStr, ",") {
			if b = strings.TrimSpace(b); b != "" {
				opts.Branches = append(opts.Branches, archive.BranchSpec{Name: b})
			}
		}
	} else {
		sc := bufio.NewReader(os.Stdin)
		ask := func(label, def string) string {
			if def != "" {
				fmt.Printf("%s [%s]: ", label, def)
			} else {
				fmt.Printf("%s: ", label)
			}
			line, _ := sc.ReadString('\n')
			line = strings.TrimSpace(line)
			if line == "" {
				return def
			}
			return line
		}
		fmt.Println("=== Инициализация нового семейного архива drevo ===")
		fmt.Println("Внимание: текущие карточки в people/ и unclassified/ будут заменены чистой заготовкой.")
		ans := strings.ToLower(ask("Продолжить? (y/N)", "n"))
		if ans != "y" && ans != "yes" && ans != "д" && ans != "да" {
			fmt.Println("Отменено.")
			return nil
		}
		full := ask("ФИО пробанда (центр древа)", "Иванов Иван Сергеевич")
		sx := strings.ToUpper(ask("Пол (M / F)", "M"))
		yrStr := ask("Год рождения пробанда", "1995")
		yr, _ := strconv.Atoi(yrStr)
		pl := ask("Место рождения (можно пропустить)", "")
		sur := strings.Fields(full)[0]
		t := ask("Название архива", "Древо семьи "+sur)
		brLine := ask("Основные ветви (через запятую)", sur)

		opts = archive.InitOptions{
			Title:        t,
			ProbandFull:  full,
			ProbandSex:   sx,
			ProbandYear:  yr,
			ProbandPlace: pl,
		}
		for _, b := range strings.Split(brLine, ",") {
			if b = strings.TrimSpace(b); b != "" {
				opts.Branches = append(opts.Branches, archive.BranchSpec{Name: b})
			}
		}
	}

	pid, dataPath, err := archive.InitScaffold(r, opts)
	if err != nil {
		return err
	}
	fmt.Printf("Готово! Пробанд: %s\nКарточка: %s\n", pid, dataPath)
	if !*noBuild {
		if uiHTML, err := fs.ReadFile(webui.Dist, "dist/index.html"); err == nil {
			if a, err := archive.Load(r); err == nil {
				_, _ = archive.BuildOffline(a, uiHTML, false, false, false)
			}
		}
	}
	return nil
}

func runImport(args []string) error {
	fsFlags := flag.NewFlagSet("import", flag.ExitOnError)
	root := fsFlags.String("dir", "", "корневая папка архива")
	clearDemo := fsFlags.Bool("clear-demo", false, "удалить текущие карточки перед импортом")
	probandName := fsFlags.String("proband-name", "", "подстрока ФИО пробанда")
	title := fsFlags.String("title", "", "название архива")

	// Allow flags both before and after positional gedcom path
	var pos []string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			if !strings.Contains(args[i], "=") && args[i] != "--clear-demo" && args[i] != "-clear-demo" && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		} else {
			pos = append(pos, args[i])
		}
	}
	_ = fsFlags.Parse(flagArgs)
	if len(pos) < 1 {
		return fmt.Errorf("укажите путь к файлу .ged: drevo import tree.ged [--clear-demo]")
	}

	res, err := archive.ImportGEDCOM(pos[0], getRoot(*root), *clearDemo, *probandName, *title)
	if err != nil {
		return err
	}
	fmt.Printf("Импортировано персон: %d\nПробанд: %s\nВетви: %s\n", res.Written, res.ProbandSlug, strings.Join(res.Branches, ", "))
	fmt.Println("Дальше выполните: drevo check && drevo build (или drevo serve)")
	return nil
}

func runZip(args []string) error {
	fsFlags := flag.NewFlagSet("zip", flag.ExitOnError)
	root := fsFlags.String("dir", "", "корневая папка архива")
	out := fsFlags.String("out", "family-archive.zip", "имя выходного ZIP")
	_ = fsFlags.Parse(args)

	r := getRoot(*root)
	a, err := archive.Load(r)
	if err != nil {
		return err
	}
	vr := archive.Validate(a, true, 0)
	if !vr.OK() {
		return fmt.Errorf("валидация не пройдена (%d ошибок) — исправьте перед сборкой ZIP", len(vr.Errors))
	}
	outPath := *out
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(r, outPath)
	}
	commit, size, err := archive.ExportZip(r, outPath)
	if err != nil {
		return err
	}
	fmt.Printf("ZIP создан: %s (%d байт, Git HEAD %s)\n", outPath, size, commit[:12])
	return nil
}

func runStats(args []string) error {
	fsFlags := flag.NewFlagSet("stats", flag.ExitOnError)
	root := fsFlags.String("dir", "", "корневая папка архива")
	_ = fsFlags.Parse(args)

	a, err := archive.Load(getRoot(*root))
	if err != nil {
		return err
	}
	statuses := map[string]int{}
	fams := map[string]int{}
	for pid, p := range a.People {
		statuses[p.Status]++
		parts := strings.Split(a.PersonDirs[pid], "/")
		if len(parts) >= 2 {
			fams[parts[1]]++
		}
	}
	fmt.Printf("Карточки — %d\n", len(a.People))
	printCountMap(statuses)
	printCountMap(fams)
	fmt.Printf("Неразобранные документы — %d\n", len(a.Unclassified.Docs))
	return nil
}

func printCountMap(m map[string]int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, m[k]))
	}
	fmt.Println("  " + strings.Join(parts, ", "))
}

func runFind(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("укажите имя или ID: drevo find Соколов")
	}
	a, err := archive.Load(getRoot(""))
	if err != nil {
		return err
	}
	norm := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "ё", "е") }
	terms := strings.Fields(norm(strings.Join(args, " ")))

	pids := make([]string, 0, len(a.People))
	for k := range a.People {
		pids = append(pids, k)
	}
	sort.Strings(pids)

	found := false
	for _, pid := range pids {
		p := a.People[pid]
		hay := norm(strings.Join(append([]string{pid, p.Name.Full, p.Name.Short}, append(p.Name.AsWritten, p.Name.Variants...)...), " "))
		ok := true
		for _, t := range terms {
			if !strings.Contains(hay, t) {
				ok = false
				break
			}
		}
		if ok {
			fmt.Printf("%s\t%s\t%s\t%s/data.yaml\n", pid, p.Name.Full, p.Status, a.PersonDirs[pid])
			found = true
		}
	}
	if !found {
		return fmt.Errorf("совпадений нет")
	}
	return nil
}

func runShow(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("укажите ID карточки: drevo show sokolov-ivan-1914")
	}
	a, err := archive.Load(getRoot(""))
	if err != nil {
		return err
	}
	rel, ok := a.PersonDirs[args[0]]
	if !ok {
		return fmt.Errorf("нет карточки %s", args[0])
	}
	b, err := os.ReadFile(filepath.Join(a.Root, filepath.FromSlash(rel), "data.yaml"))
	if err != nil {
		return err
	}
	fmt.Print(string(b))
	return nil
}
