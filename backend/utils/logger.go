package utils

import (
	"io"
	"node-herder/models/logging"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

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

// RemoteHook forwards log entries to the browser while remote logging is enabled.
// It intentionally keeps no level filter: the hub logger's configured level is the single
// threshold and logrus filters entries before invoking hooks (spec 138).
type RemoteHook struct {
	// mu guards emitter against concurrent Configure/Remove/registration while background
	// goroutines log. Without it, removing the hook could clear the emitter between Fire's
	// check and call.
	mu      sync.RWMutex
	emitter logging.RemoteHookEmitter
	enabled atomic.Bool
}

func newRemoteHook() *RemoteHook {
	return &RemoteHook{}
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
	h.mu.RUnlock()
	if emitter == nil {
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

// warnUnfiltered writes one warning without consulting the configured logger level,
// so a legacy-configuration notice cannot be hidden when the hub level is error or fatal.
// It bypasses hooks because registration runs before the remote hook is attached.
func (l *logger) warnUnfiltered(message string) {
	entry := logrus.NewEntry(l.log)
	entry.Level = logrus.WarnLevel
	entry.Message = message
	entry.Time = time.Now()
	formatted, err := l.log.Formatter.Format(entry)
	if err != nil {
		return
	}
	_, _ = l.log.Out.Write(formatted)
}

// RegisterRemoteLoggerHook streams log entries to connected clients through emitter.
// The hub's configured logger level is the single stream threshold and filters entries
// before hooks fire. The legacy LOG_STREAM_LEVEL variable is ignored and reported once
// even when the configured logger level is error or fatal.
func RegisterRemoteLoggerHook(emitter logging.RemoteHookEmitter) {
	log.Infof("Remote hook registered")
	if os.Getenv("LOG_STREAM_LEVEL") != "" {
		log.warnUnfiltered("LOG_STREAM_LEVEL is ignored; browser log streaming follows the configured hub logger level")
	}
	remoteHook.Configure(emitter)
	log.AddHook(remoteHook)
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
