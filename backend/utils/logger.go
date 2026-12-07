package utils

import (
	"io"
	"node-herder/models/logging"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/sirupsen/logrus"
	easy "github.com/t-tomalak/logrus-easy-formatter"
	"gopkg.in/natefinch/lumberjack.v2"
)

const LogsPath string = "logs"
const LogName string = "nodeherder.log"
const LogExtension = ".log"

var log *logger = newConsoleLogger()
var remoteHook *RemoteHook = newRemoteHook()

// InitFileLogger initializes the logger with file output.
// Logs are written to both a file and stderr (Unix convention).
// stdout is reserved for program output only.
func InitFileLogger() {
	log = newFileLogger(LogName, os.Stderr)
}

type logger struct {
	log *logrus.Logger
	// local shares the output and formatter but never receives hooks. Code that runs inside
	// the remote hook's own delivery path must log here, or its log line would broadcast
	// another frame and re-enter that path.
	local *logrus.Logger
}

// sharedWriter serialises the two loggers onto one stream. logrus locks each logger
// separately, so without this the hook-bearing and hook-free entries could interleave
// mid-line when the process logs from several goroutines.
type sharedWriter struct {
	mu  sync.Mutex
	out io.Writer
}

func (w *sharedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.out.Write(p)
}

func newLoggerPair(out io.Writer) *logger {
	writer := &sharedWriter{out: out}
	formatter := &easy.Formatter{
		TimestampFormat: "2006-01-02 15:04:05.000",
		LogFormat:       "[%lvl%]: %time% - %msg%\n",
	}
	build := func() *logrus.Logger {
		return &logrus.Logger{
			Out:       writer,
			Level:     logrus.InfoLevel,
			Formatter: formatter,
			Hooks:     make(logrus.LevelHooks),
		}
	}
	return &logger{log: build(), local: build()}
}

func newConsoleLogger() *logger {
	return newLoggerPair(os.Stdout)
}

func newFileLogger(logName string, consoleOut io.Writer) *logger {
	logPath := GetLogsDir()
	lumberjackLogger := &lumberjack.Logger{
		Filename:   filepath.Join(logPath, logName),
		MaxSize:    2,     // Max size in MB
		MaxBackups: 3,     // Max number of old log files to keep
		MaxAge:     30,    // Max age in days to keep a log file
		Compress:   false, // Compress old log files
	}
	return newLoggerPair(io.MultiWriter(lumberjackLogger, consoleOut))
}

func SetLogLevel(level string) {
	log.SetLevel(level)
}

func LogTrace(msg ...interface{}) {
	log.Trace(msg...)
}

func LogDebug(msg ...interface{}) {
	log.Debug(msg...)
}

func LogInfo(msg ...interface{}) {
	log.Info(msg...)
}

func LogWarn(msg ...interface{}) {
	log.Warn(msg...)
}

func LogError(msg ...interface{}) {
	log.Error(msg...)
}

func LogTracef(format string, msg ...interface{}) {
	log.Tracef(format, msg...)
}

func LogDebugf(format string, msg ...interface{}) {
	log.Debugf(format, msg...)
}

func LogInfof(format string, msg ...interface{}) {
	log.Infof(format, msg...)
}

func LogWarnf(format string, msg ...interface{}) {
	log.Warnf(format, msg...)
}

func LogErrorf(format string, msg ...interface{}) {
	log.Errorf(format, msg...)
}

// LogLocalDebug writes to the process log without firing remote hooks. Callers inside the
// remote hook's delivery path use it so a diagnostic cannot broadcast another frame.
func LogLocalDebug(msg ...interface{}) {
	log.local.Debug(msg...)
}

// LogLocalDebugf is the formatted form of LogLocalDebug.
func LogLocalDebugf(format string, msg ...interface{}) {
	log.local.Debugf(format, msg...)
}

// LogLocalWarnf is the hook-free formatted warning logger.
func LogLocalWarnf(format string, msg ...interface{}) {
	log.local.Warnf(format, msg...)
}

// LogLocalErrorf is the hook-free formatted error logger.
func LogLocalErrorf(format string, msg ...interface{}) {
	log.local.Errorf(format, msg...)
}

type RemoteHook struct {
	levels []logrus.Level
	// mu guards emitter and levels against concurrent Configure/Remove/registration while
	// background goroutines log. Without it, removing the hook could clear the emitter
	// between Fire's check and call.
	mu      sync.RWMutex
	emitter logging.RemoteHookEmitter
	enabled atomic.Bool
}

func newRemoteHook() *RemoteHook {
	return &RemoteHook{
		// Warning is the default browser stream floor (spec 094). LOG_STREAM_LEVEL can widen
		// or narrow it, but never below the local logger's own level.
		levels: warningLevels(),
	}
}

// SetLevels replaces the remote stream threshold. The hook is registered for every level and
// filters in Fire, because logrus snapshots Levels() when AddHook runs.
func (h *RemoteHook) SetLevels(levels []logrus.Level) {
	h.mu.Lock()
	h.levels = levels
	h.mu.Unlock()
}

func (h *RemoteHook) Configure(emitter logging.RemoteHookEmitter) {
	h.mu.Lock()
	h.emitter = emitter
	h.mu.Unlock()
}

func (h *RemoteHook) Levels() []logrus.Level {
	return logrus.AllLevels
}

func (h *RemoteHook) Enabled(enabled bool) {
	h.enabled.Store(enabled)
}

func (h *RemoteHook) Fire(entry *logrus.Entry) error {
	if !h.enabled.Load() {
		return nil
	}
	h.mu.RLock()
	emitter := h.emitter
	levels := h.levels
	h.mu.RUnlock()
	if emitter == nil {
		return nil
	}
	if levels == nil {
		levels = warningLevels()
	}
	if !containsLevel(levels, entry.Level) {
		return nil
	}

	// Broadcast the structured message directly. The transport encodes it once;
	// a marshal/unmarshal round-trip here bought nothing and ran for every line.
	return emitter.Broadcast("logger", logging.LogMessage{
		Level:     entry.Level.String(),
		Message:   entry.Message,
		Timestamp: entry.Time.UnixMilli(),
	})
}

func containsLevel(levels []logrus.Level, target logrus.Level) bool {
	for _, level := range levels {
		if level == target {
			return true
		}
	}
	return false
}

// RegisterRemoteLoggerHook streams log entries to connected clients through emitter. The
// optional LOG_STREAM_LEVEL (logrus level name, e.g. "warning") sets the browser stream floor;
// unset or invalid means warning. Local logs are unaffected, and the local level still filters
// before hooks fire.
func RegisterRemoteLoggerHook(emitter logging.RemoteHookEmitter) {
	log.Infof("Remote hook registered")

	remoteHook.SetLevels(streamLevels(os.Getenv("LOG_STREAM_LEVEL")))
	remoteHook.Configure(emitter)
	log.AddHook(remoteHook)
}

// streamLevels returns the levels at or above (more severe than) name. An empty or invalid name
// falls back to warning and is reported so a typo does not go unnoticed.
func streamLevels(name string) []logrus.Level {
	if name == "" {
		name = "warning"
	}
	limit, err := logrus.ParseLevel(name)
	if err != nil {
		log.Warnf("LOG_STREAM_LEVEL=%q is not a log level; streaming warning and above", name)
		limit = logrus.WarnLevel
	}
	return levelsAtOrAbove(limit)
}

func warningLevels() []logrus.Level {
	return levelsAtOrAbove(logrus.WarnLevel)
}

func levelsAtOrAbove(limit logrus.Level) []logrus.Level {
	levels := make([]logrus.Level, 0, len(logrus.AllLevels))
	for _, level := range logrus.AllLevels {
		if level <= limit {
			levels = append(levels, level)
		}
	}
	return levels
}

func RemoveRemoteLoggerHook() {
	// Disable and detach first; in-flight Fire calls hold their own snapshot and finish safely.
	remoteHook.Enabled(false)
	remoteHook.Configure(nil)
	log.log.ReplaceHooks(logrus.LevelHooks{})

	log.Infof("Remote hook unregistered")
}

func EnableRemoteLoggerHook(enabled bool) {
	remoteHook.Enabled(enabled)

	//log.Infof("Remote hook enabled: %v", enabled)
}

func (l *logger) SetLevel(level string) {
	if level == "" {
		level = "info"
	}

	ll, err := logrus.ParseLevel(level)
	if err != nil {
		l.Errorf("undefined level %s", level)
		return
	}

	l.log.SetLevel(ll)
	l.local.SetLevel(ll)
	l.Infof("set loglevel: %s", ll.String())
}

func (l *logger) Trace(msg ...interface{}) {
	l.log.Trace(msg...)
}

func (l *logger) Debug(msg ...interface{}) {
	l.log.Debug(msg...)
}

func (l *logger) Info(msg ...interface{}) {
	l.log.Info(msg...)
}

func (l *logger) Warn(msg ...interface{}) {
	l.log.Warning(msg...)
}

func (l *logger) Error(msg ...interface{}) {
	l.log.Error(msg...)
}

func (l *logger) Tracef(format string, msg ...interface{}) {
	l.log.Tracef(format, msg...)
}

func (l *logger) Debugf(format string, msg ...interface{}) {
	l.log.Debugf(format, msg...)
}

func (l *logger) Infof(format string, msg ...interface{}) {
	l.log.Infof(format, msg...)
}

func (l *logger) Warnf(format string, msg ...interface{}) {
	l.log.Warnf(format, msg...)
}

func (l *logger) Errorf(format string, msg ...interface{}) {
	l.log.Errorf(format, msg...)
}

func (l *logger) AddHook(hook logrus.Hook) {
	l.log.AddHook(hook)
}
