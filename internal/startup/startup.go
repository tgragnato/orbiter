package startup

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	_ "github.com/jackc/pgx/v5/stdlib"
	"tgragnato.it/orbiter/internal/backup"
	"tgragnato.it/orbiter/internal/configuration"
	"tgragnato.it/orbiter/internal/ml"
	"tgragnato.it/orbiter/internal/portfolio"
	"tgragnato.it/orbiter/internal/portfolio/analytics"
	"tgragnato.it/orbiter/internal/portfolio/data"
	"tgragnato.it/orbiter/internal/portfolio/featurizer"
	"tgragnato.it/orbiter/internal/portfolio/feed"
	"tgragnato.it/orbiter/internal/portfolio/fx"
	"tgragnato.it/orbiter/internal/signal"
	"tgragnato.it/orbiter/internal/signal/taa"
	signals "tgragnato.it/orbiter/internal/tui"
)

var errUnsupportedHorizonDispatcher = errors.New(
	"startup: signal dispatcher does not support horizon snapshots",
)

// Sentinel errors for configuration parsing.
var (
	// ErrUnexpectedArgs is returned when unexpected positional arguments are passed.
	ErrUnexpectedArgs = errors.New("unexpected positional arguments")
	// ErrMissingDSN is returned when no PostgreSQL DSN is provided.
	ErrMissingDSN = errors.New("missing PostgreSQL DSN: provide --dsn or DATABASE_URL")
)

// Default broker configuration values.
const (
	defaultTaxRate          = 0.26
	defaultBrokerFeePercent = 0.0019
	defaultMaxBrokerFee     = 18.90
	defaultBuffer           = 0.01
)

// Default ML walk-forward configuration values.
const (
	mlTrainSize  = 1250
	mlTestSize   = 60
	mlNTrees     = 50
	mlMaxDepth   = 5
	mlMinSamples = 10
)

// priceFeedInterval is the interval between price feed refresh runs.
const priceFeedInterval = 30 * time.Minute

// httpClientTimeout is the timeout for the Yahoo Finance HTTP client.
const httpClientTimeout = 30 * time.Second

type config struct {
	dsn string
}

//nolint:gochecknoglobals // test injection points; replaced in tests via t.Cleanup
var (
	openPostgresFn = openPostgres
	bootstrapFn    = configuration.Bootstrap
	newSignalRTFn  = signal.NewRuntime
	newStoreFn     = func(sqlDB *sql.DB) portfolio.HoldingsStore { return portfolio.NewPostgresStore(sqlDB) }
	newRootModelFn = func(
		store portfolio.HoldingsStore,
		readModel signal.ReadModel,
		mlEngine signals.MLEngine,
		txStore portfolio.TransactionStore,
		configSvc signals.SettingsService,
		logCh signals.LogChannel,
		twrEngine *analytics.TWREngine,
		baseCurrency string,
	) tea.Model {
		return signals.NewRootModelWithMetrics(
			store, readModel, "MAIN", mlEngine, txStore, configSvc, logCh, twrEngine, baseCurrency,
		)
	}
	newProgramFn = func(model tea.Model, options ...tea.ProgramOption) programRunner {
		return tea.NewProgram(model, options...)
	}
)

type programRunner interface {
	Run() (tea.Model, error)
}

// Run dispatches to backup/restore subcommands or starts the TUI.
func Run(ctx context.Context, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "backup":
			err := backup.RunBackup(ctx, args[1:], os.Getenv)
			if err != nil {
				return fmt.Errorf("backup: %w", err)
			}

			return nil
		case "restore":
			err := backup.RunRestore(ctx, args[1:], os.Getenv)
			if err != nil {
				return fmt.Errorf("restore: %w", err)
			}

			return nil
		}
	}

	return runTUI(ctx, args)
}

func runTUI(ctx context.Context, args []string) error {
	conf, err := parseConfig(args, os.Getenv)
	if err != nil {
		return err
	}

	sqlDB, err := openPostgresFn(ctx, conf.dsn)
	if err != nil {
		return err
	}

	defer func() { _ = sqlDB.Close() }()

	configSvc, err := bootstrapFn(ctx, sqlDB)
	if err != nil {
		return fmt.Errorf("configuration bootstrap failed: %w", err)
	}

	// Derive a child context so background goroutines stop when the TUI exits.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	return runTUIApplication(ctx, sqlDB, configSvc)
}

type runtimeServices struct {
	store          portfolio.HoldingsStore
	txStore        portfolio.TransactionStore
	priceStore     feed.PriceStore
	logCh          signals.LogChannel
	yahooProvider  *data.YahooProvider
	fxSvc          *fx.Service
	candleProvider data.DataProvider
	runner         *horizonRunner
	baseCurrency   string
	brokerConfig   configuration.TAABrokerConfig
}

func runTUIApplication(ctx context.Context, sqlDB *sql.DB, configSvc *configuration.Service) error {
	services := initializeRuntimeServices(ctx, sqlDB, configSvc)

	signalRuntime, taaEngine, err := createHorizonRuntime(services)
	if err != nil {
		return err
	}

	startHorizonEvaluation(ctx, services.runner, taaEngine)

	analyticsRepo := analytics.NewPostgresRepository(sqlDB)
	twrEngine := analytics.NewTWREngine(analyticsRepo)

	if store, ok := services.store.(*portfolio.PostgresStore); ok {
		store.WithPortfolioID("MAIN")
	}

	priceFeed := newPriceFeed(ctx, services, twrEngine)
	rootModel := newApplicationRootModel(services, signalRuntime, priceFeed, twrEngine, taaEngine, configSvc)
	program := newProgramFn(rootModel, tea.WithAltScreen())

	_, runErr := program.Run()
	if runErr != nil {
		return fmt.Errorf("tui runtime failed: %w", runErr)
	}

	return nil
}

func initializeRuntimeServices(
	ctx context.Context,
	sqlDB *sql.DB,
	configSvc *configuration.Service,
) runtimeServices {
	yahooAPIKey, baseCurrency, brokerConfig := readRuntimeConfig(ctx, configSvc)
	store := newStoreFn(sqlDB)
	txStore, _ := store.(portfolio.TransactionStore)
	priceStore, _ := store.(feed.PriceStore)

	logCh := signals.NewLogChannel()
	slog.SetDefault(slog.New(signals.NewTUIHandler(logCh)))

	yahooProvider := data.NewYahooProvider(&http.Client{
		Timeout:       httpClientTimeout,
		Transport:     nil,
		CheckRedirect: nil,
		Jar:           nil,
	}).WithAPIKey(yahooAPIKey)
	fxStore := fx.NewPostgresStore(sqlDB)
	fxProvider := data.NewYahooFXProviderWithProvider(yahooProvider)
	fxSvc := fx.NewService(fxProvider, fxStore)

	var candleProvider data.DataProvider = yahooProvider
	if candleStore, ok := store.(data.CandleStorer); ok {
		candleProvider = data.NewCachingProvider(yahooProvider, candleStore)
	}

	var historyProvider featurizer.HorizonHistoryProvider = directHorizonHistory{provider: yahooProvider}
	if historyStore, ok := store.(data.HistoryStorer); ok {
		historyProvider = data.NewHistoryProvider(yahooProvider, historyStore)
	} else {
		slog.Warn("ml: persistent historical cache is unavailable")
	}

	runner := newHorizonRunner(store, historyProvider, ml.NewCheckpoint(sqlDB), ml.WalkForwardConfig{
		TrainSize: mlTrainSize, TestSize: mlTestSize, NTrees: mlNTrees,
		MaxDepth: mlMaxDepth, MinSamples: mlMinSamples,
		Embargo: 0, LabelHorizon: 0, FeaturesPerSplit: 0,
	}).WithFXService(fxSvc, baseCurrency)

	return runtimeServices{
		store: store, txStore: txStore, priceStore: priceStore,
		logCh: logCh, yahooProvider: yahooProvider, fxSvc: fxSvc,
		candleProvider: candleProvider, runner: runner,
		baseCurrency: baseCurrency, brokerConfig: brokerConfig,
	}
}

func readRuntimeConfig(
	ctx context.Context,
	configSvc *configuration.Service,
) (string, string, configuration.TAABrokerConfig) {
	apiKey := ""
	baseCurrency := "EUR"

	brokerConfig := configuration.TAABrokerConfig{
		TaxRate:          defaultTaxRate,
		BrokerFeePercent: defaultBrokerFeePercent,
		MaxBrokerFee:     defaultMaxBrokerFee,
		Buffer:           defaultBuffer,
	}
	if configSvc == nil {
		return apiKey, baseCurrency, brokerConfig
	}

	credentials, err := configSvc.GetYahooCredentials(ctx)
	if err != nil {
		slog.Warn("startup: could not read yahoo credentials", "error", err)
	} else {
		apiKey = credentials.APIKey
	}

	currency, err := configSvc.GetBaseCurrency(ctx)
	if err != nil {
		slog.Warn("startup: could not read base currency, defaulting to EUR", "error", err)
	} else if currency != "" {
		baseCurrency = currency
	}

	configuredBroker, err := configSvc.GetBrokerConfig(ctx)
	if err != nil {
		slog.Warn("startup: could not read broker config, using defaults", "error", err)
	} else {
		brokerConfig = configuredBroker
	}

	return apiKey, baseCurrency, brokerConfig
}

func createHorizonRuntime(services runtimeServices) (signal.Runtime, *taa.Engine, error) {
	signalRuntime := newSignalRTFn()

	publisher, ok := signalRuntime.Dispatcher.(interface {
		PublishHorizonEvaluation(at time.Time, core []signal.Message, horizons []signal.HorizonResult)
	})
	if !ok {
		return signal.Runtime{}, nil, errUnsupportedHorizonDispatcher
	}

	publisher.PublishHorizonEvaluation(time.Time{}, nil, nil)

	taaEngine := taa.NewHorizonEngine(
		services.store,
		taa.NullPMCReader{},
		services.runner,
		signalRuntime.Dispatcher,
		taa.Config{
			TaxRate:          services.brokerConfig.TaxRate,
			BrokerFeePercent: services.brokerConfig.BrokerFeePercent,
			MaxBrokerFee:     services.brokerConfig.MaxBrokerFee,
			Buffer:           services.brokerConfig.Buffer,
			Currency:         services.baseCurrency,
		},
	).WithFXService(services.fxSvc)

	return signalRuntime, taaEngine, nil
}

func startHorizonEvaluation(ctx context.Context, runner *horizonRunner, taaEngine *taa.Engine) {
	go runner.run(ctx)
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-runner.ready:
		}

		evalErr := taaEngine.Evaluate(ctx)
		if evalErr != nil {
			slog.Warn("taa initial evaluation failed", "error", evalErr)
		}

		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-runner.updates:
				updateErr := taaEngine.Evaluate(ctx)
				if updateErr != nil {
					slog.Warn("taa model update evaluation failed", "error", updateErr)
				}
			case <-ticker.C:
				periodicErr := taaEngine.Evaluate(ctx)
				if periodicErr != nil {
					slog.Warn("taa periodic evaluation failed", "error", periodicErr)
				}
			}
		}
	}()
}

func newPriceFeed(
	ctx context.Context,
	services runtimeServices,
	twrEngine *analytics.TWREngine,
) *feed.Updater {
	if services.priceStore == nil {
		return nil
	}

	var priceFeed *feed.Updater
	if dividendSyncer, ok := services.store.(feed.DividendSyncer); ok {
		priceFeed = feed.NewWithDividendSync(
			services.priceStore, dividendSyncer, services.candleProvider, priceFeedInterval,
		)
	} else {
		priceFeed = feed.New(services.priceStore, services.candleProvider, priceFeedInterval)
	}

	priceFeed.WithNAVSnapshot(services.store, twrEngine, "MAIN")
	priceFeed.WithFXService(services.fxSvc, services.baseCurrency)

	if backfiller, ok := services.store.(feed.NAVBackfiller); ok {
		priceFeed.WithNAVBackfill(backfiller)
		priceFeed.WithCashFlowRecorder(twrEngine)
	}

	if splitPersister, ok := services.store.(feed.SplitPersister); ok {
		priceFeed.WithSplitPersister(splitPersister)
	}

	if watchlistStore, ok := services.store.(feed.WatchlistPriceStore); ok {
		priceFeed.WithWatchlistUpdater(watchlistStore)
	}

	go priceFeed.Run(ctx)

	return priceFeed
}

func newApplicationRootModel(
	services runtimeServices,
	signalRuntime signal.Runtime,
	priceFeed *feed.Updater,
	twrEngine *analytics.TWREngine,
	taaEngine *taa.Engine,
	configSvc *configuration.Service,
) tea.Model {
	var settingsSvc signals.SettingsService
	if configSvc != nil {
		settingsSvc = configSvc
	}

	rootModel := newRootModelFn(
		services.store,
		signalRuntime.ReadModel,
		services.runner,
		services.txStore,
		settingsSvc,
		services.logCh,
		twrEngine,
		services.baseCurrency,
	)
	// Wire hot-reload support when the concrete RootModel is available.
	// In tests newRootModelFn may return a fake that does not implement these setters,
	// in which case the type assertion returns ok=false and we skip gracefully.
	if rm, ok := rootModel.(signals.RootModel); ok {
		rootModel = rm.WithYahooProvider(services.yahooProvider).WithUpdater(priceFeed).WithTAAEngine(taaEngine)
	}

	return rootModel
}

func parseConfig(args []string, lookupEnv func(string) string) (config, error) {
	var conf config

	flagSet := flag.NewFlagSet("orbiter", flag.ContinueOnError)
	flagSet.StringVar(&conf.dsn, "dsn", "", "PostgreSQL DSN")

	parseErr := flagSet.Parse(args)
	if parseErr != nil {
		return config{}, fmt.Errorf("parse flags: %w", parseErr)
	}

	if len(flagSet.Args()) > 0 {
		return config{}, fmt.Errorf("%w: %s", ErrUnexpectedArgs, strings.Join(flagSet.Args(), " "))
	}

	conf.dsn = strings.TrimSpace(conf.dsn)
	if conf.dsn == "" {
		conf.dsn = strings.TrimSpace(lookupEnv("DATABASE_URL"))
	}

	if conf.dsn == "" {
		return config{}, ErrMissingDSN
	}

	return conf, nil
}

func openPostgres(ctx context.Context, dsn string) (*sql.DB, error) {
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	pingErr := sqlDB.PingContext(ctx)
	if pingErr != nil {
		_ = sqlDB.Close()

		return nil, fmt.Errorf("failed to ping database with DSN %q: %w", dsn, pingErr)
	}

	return sqlDB, nil
}
