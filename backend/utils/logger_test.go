package utils_test

import (
	"encoding/json"
	"fmt"
	"github.com/sirupsen/logrus"
	"node-herder/mocks"
	"node-herder/models/logging"
	"node-herder/utils"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func setup() {
	utils.RemoveRemoteLoggerHook()
}

type streamRecorder struct {
	mu       sync.Mutex
	prefix   string
	messages []logging.LogMessage
}

func newStreamRecorder(prefix string) *streamRecorder {
	return &streamRecorder{prefix: prefix}
}

func (r *streamRecorder) emitter() logging.RemoteHookEmitter {
	return mocks.NewMockRemoteLoggerEmitter(func(_ string, data interface{}) error {
		message, err := json.Marshal(data)
		if err != nil {
			return err
		}
		var entry logging.LogMessage
		if err := json.Unmarshal(message, &entry); err != nil {
			return err
		}
		if !strings.HasPrefix(entry.Message, r.prefix) {
			return nil
		}
		r.mu.Lock()
		r.messages = append(r.messages, entry)
		r.mu.Unlock()
		return nil
	})
}

func (r *streamRecorder) levels() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	levels := make([]string, len(r.messages))
	for i, message := range r.messages {
		levels[i] = message.Level
	}
	return levels
}

func (r *streamRecorder) reset() {
	r.mu.Lock()
	r.messages = nil
	r.mu.Unlock()
}

func assertStreamLevels(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("streamed levels = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("streamed levels = %v, want %v", got, want)
		}
	}
}

func TestRemoteLoggerFollowsConfiguredLogLevel(t *testing.T) {
	setup()
	t.Cleanup(func() {
		utils.EnableRemoteLoggerHook(false)
		utils.RemoveRemoteLoggerHook()
		utils.SetLogLevel("info")
	})
	t.Setenv("LOG_STREAM_LEVEL", "")
	utils.SetLogLevel("info")
	recorder := newStreamRecorder("follow-level-")
	utils.RegisterRemoteLoggerHook(recorder.emitter())
	utils.EnableRemoteLoggerHook(true)

	utils.LogDebug("follow-level-debug-hidden")
	utils.LogInfo("follow-level-info")
	utils.LogWarn("follow-level-warning")
	utils.LogError("follow-level-error")
	// The local logger gates entries before hooks fire; the hook has no
	// independent warning floor.
	assertStreamLevels(t, recorder.levels(), []string{"info", "warning", "error"})

	recorder.reset()
	utils.SetLogLevel("debug")
	utils.LogTrace("follow-level-trace-hidden")
	utils.LogDebug("follow-level-debug")
	utils.LogInfo("follow-level-info-debug")
	assertStreamLevels(t, recorder.levels(), []string{"debug", "info"})

	recorder.reset()
	utils.SetLogLevel("warning")
	utils.LogInfo("follow-level-info-hidden")
	utils.LogWarn("follow-level-warning")
	utils.LogError("follow-level-error-warning")
	assertStreamLevels(t, recorder.levels(), []string{"warning", "error"})
}

func TestRemoteLoggerIgnoresLegacyStreamLevel(t *testing.T) {
	setup()
	t.Cleanup(func() {
		utils.EnableRemoteLoggerHook(false)
		utils.RemoveRemoteLoggerHook()
		utils.SetLogLevel("info")
	})
	t.Setenv("LOG_STREAM_LEVEL", "error")
	utils.SetLogLevel("info")
	recorder := newStreamRecorder("legacy-stream-level-")
	utils.RegisterRemoteLoggerHook(recorder.emitter())
	utils.EnableRemoteLoggerHook(true)

	utils.LogDebug("legacy-stream-level-debug-hidden")
	utils.LogInfo("legacy-stream-level-info")
	assertStreamLevels(t, recorder.levels(), []string{"info"})
}

func TestRemoteLoggerEmitter(t *testing.T) {

	setup()
	t.Cleanup(func() {
		utils.EnableRemoteLoggerHook(false)
		utils.RemoveRemoteLoggerHook()
		utils.SetLogLevel("info")
	})
	utils.SetLogLevel("debug")

	testIndex := 0
	expectedEventName := "logger"
	testCases := []struct {
		message string
		level   string
	}{
		{message: "message-debug-1", level: "debug"},
		{message: "message-info-1", level: "info"},
		{message: "message-warning-1", level: "warning"},
		{message: "message-error-1", level: "error"},
		{message: "message-error-2", level: "error"},
		{message: "message-debug-2", level: "debug"},
		{message: "message-debug-3", level: "debug"},
		{message: "message-info-2", level: "info"},
		{message: "message-warning-2", level: "warning"},
	}

	handler := func(eventName string, data interface{}) error {

		message, err := json.Marshal(data)
		if err != nil {
			t.Errorf("Failed to marshal message: %v", err.Error())
		}

		fmt.Println("handler called with ", string(message))

		testCase := testCases[testIndex]

		if eventName != expectedEventName {
			t.Errorf("event name is not correct want: %s got: %s", expectedEventName, eventName)
		}
		var logMessage logging.LogMessage
		err = json.Unmarshal(message, &logMessage)

		if err != nil {
			t.Errorf("Failed to unmarshal message: %v", err.Error())
		}

		if logMessage.Message != testCase.message {
			t.Errorf("log message is not correct want: %s got: %s", testCase.message, logMessage.Message)
		}

		if logMessage.Level != testCase.level {
			t.Errorf("log level is not correct want: %s got: %s", testCase.level, logMessage.Level)
		}

		return nil
	}
	emitter := mocks.NewMockRemoteLoggerEmitter(handler)
	utils.RegisterRemoteLoggerHook(emitter)

	utils.EnableRemoteLoggerHook(true)

	for _, testCase := range testCases {
		if testCase.level == "info" {
			utils.LogInfo(testCase.message)
		} else if testCase.level == "warning" {
			utils.LogWarn(testCase.message)
		} else if testCase.level == "error" {
			utils.LogError(testCase.message)
		} else if testCase.level == "debug" {
			utils.LogDebug(testCase.message)
		} else {
			t.Errorf("Unsupported log level")
		}

		testIndex++
	}

}

func TestRemoteHookBroadcastsStructuredMessage(t *testing.T) {
	hook := &utils.RemoteHook{}
	var delivered logging.LogMessage
	hook.Configure(mocks.NewMockRemoteLoggerEmitter(func(_ string, data interface{}) error {
		message, ok := data.(logging.LogMessage)
		if !ok {
			t.Fatalf("emitter payload type = %T, want logging.LogMessage", data)
		}
		delivered = message
		return nil
	}))
	hook.Enabled(true)

	entry := logrus.NewEntry(logrus.New())
	entry.Level = logrus.WarnLevel
	entry.Message = "structured line"
	entry.Time = time.UnixMilli(1234)
	if err := hook.Fire(entry); err != nil {
		t.Fatal(err)
	}
	if delivered.Level != "warning" || delivered.Message != "structured line" || delivered.Timestamp != 1234 {
		t.Fatalf("delivered = %+v", delivered)
	}
}

func TestRemoteHookConcurrentToggleAndDelivery(t *testing.T) {
	hook := &utils.RemoteHook{}
	var calls atomic.Int32
	hook.Configure(mocks.NewMockRemoteLoggerEmitter(func(name string, payload interface{}) error {
		if name != "logger" {
			t.Errorf("unexpected event: %s", name)
		}
		calls.Add(1)
		return nil
	}))
	entry := logrus.NewEntry(logrus.New())
	entry.Message = "concurrency fixture"
	hook.Enabled(false)
	if err := hook.Fire(entry); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatal("disabled hook emitted")
	}
	hook.Enabled(true)
	if err := hook.Fire(entry); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("enabled hook did not emit")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				hook.Enabled(j%2 == 0)
				if err := hook.Fire(entry); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	hook.Enabled(false)
	before := calls.Load()
	if err := hook.Fire(entry); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != before {
		t.Fatal("disabled hook emitted after workers finished")
	}
}

func TestRemoteHookEmitterCanDisableWithoutDeadlock(t *testing.T) {
	hook := &utils.RemoteHook{}
	hook.Configure(mocks.NewMockRemoteLoggerEmitter(func(string, interface{}) error {
		hook.Enabled(false)
		return fmt.Errorf("emitter failure")
	}))
	hook.Enabled(true)
	if err := hook.Fire(logrus.NewEntry(logrus.New())); err == nil || err.Error() != "emitter failure" {
		t.Fatalf("emitter error not propagated: %v", err)
	}
	if err := hook.Fire(logrus.NewEntry(logrus.New())); err != nil {
		t.Fatalf("disabled hook called emitter: %v", err)
	}
}

// A local log line must never re-enter the remote hook. Code running inside the hook's
// own delivery path (WS session callbacks) uses it; broadcasting its diagnostic would
// produce another frame, another error and another log line in a loop.
func TestLogLocalDoesNotFireRemoteHook(t *testing.T) {
	setup()
	var calls atomic.Int32
	utils.RegisterRemoteLoggerHook(mocks.NewMockRemoteLoggerEmitter(func(string, interface{}) error {
		calls.Add(1)
		return nil
	}))
	utils.EnableRemoteLoggerHook(true)
	t.Cleanup(func() {
		utils.EnableRemoteLoggerHook(false)
		utils.RemoveRemoteLoggerHook()
	})

	utils.LogLocalDebug("local debug")
	utils.LogLocalDebugf("local %s", "debug")
	utils.LogLocalWarnf("local %s", "warning")
	utils.LogLocalErrorf("local %s", "error")
	if got := calls.Load(); got != 0 {
		t.Fatalf("local logs emitted %d remote frames, want 0", got)
	}

	utils.LogWarn("remote warning")
	if got := calls.Load(); got != 1 {
		t.Fatalf("ordinary log emitted %d remote frames, want 1", got)
	}
}

func TestRemoveRemoteLoggerHook(t *testing.T) {

	setup()

	id := 0
	expectedMessages := []string{"Test Info message"}
	handler := func(eventName string, data interface{}) error {

		message, err := json.Marshal(data)
		if err != nil {
			t.Errorf("Failed to marshal message: %v", err.Error())
		}

		var logMessage logging.LogMessage
		err = json.Unmarshal(message, &logMessage)

		if err != nil {
			t.Errorf("Failed to unmarshal message: %v", err.Error())
		}

		expecteMessage := expectedMessages[id]
		if logMessage.Message != expecteMessage {
			t.Errorf("log message is not correct want: %s got: %s", expecteMessage, logMessage.Message)
		}

		if logMessage.Level != "info" {
			t.Errorf("log level is not correct want: %s got: %s", "info", logMessage.Level)
		}

		id++
		return nil
	}

	emitter := mocks.NewMockRemoteLoggerEmitter(handler)
	utils.RegisterRemoteLoggerHook(emitter)
	utils.EnableRemoteLoggerHook(true)

	utils.LogInfo("Test Info message")

	// disable remote logger
	utils.RemoveRemoteLoggerHook()

	utils.LogInfo("Test Info message after disable remote logger")
	if id != 1 {
		t.Errorf("Remote logger should be disabled")
	}
}

func TestEnableRemoteLoggerHook(t *testing.T) {

	setup()
	t.Cleanup(func() {
		utils.EnableRemoteLoggerHook(false)
		utils.RemoveRemoteLoggerHook()
		utils.SetLogLevel("info")
	})
	utils.SetLogLevel("debug")

	testIndex := 0
	testCases := []struct {
		message string
		level   string
		enabled bool
	}{
		{message: "message-info-1", level: "info", enabled: true},
		{message: "message-warning-1", level: "warning", enabled: true},
		{message: "message-error-1", level: "error", enabled: false},
		{message: "message-error-2", level: "error", enabled: true},
		{message: "message-info-2", level: "info", enabled: true},
		{message: "message-warning-2", level: "warning", enabled: false},
		{message: "message-debug-1", level: "debug", enabled: true},
		{message: "message-debug-2", level: "debug", enabled: false},
	}

	handler := func(eventName string, data interface{}) error {

		message, err := json.Marshal(data)
		if err != nil {
			t.Errorf("Failed to marshal message: %v", err.Error())
		}
		testCase := testCases[testIndex]
		if !testCase.enabled {
			t.Errorf("hook should be disabled")
		}

		var logMessage logging.LogMessage
		err = json.Unmarshal(message, &logMessage)

		if err != nil {
			t.Errorf("Failed to unmarshal message: %v", err.Error())
		}

		if logMessage.Message != testCase.message {
			t.Errorf("log message is not correct want: %s got: %s", testCase.message, logMessage.Message)
		}

		if logMessage.Level != testCase.level {
			t.Errorf("log level is not correct want: %s got: %s", testCase.level, logMessage.Level)
		}

		return nil
	}

	emitter := mocks.NewMockRemoteLoggerEmitter(handler)
	utils.RegisterRemoteLoggerHook(emitter)

	for _, testCase := range testCases {
		utils.EnableRemoteLoggerHook(testCase.enabled)

		if testCase.level == "info" {
			utils.LogInfo(testCase.message)
		} else if testCase.level == "warning" {
			utils.LogWarn(testCase.message)
		} else if testCase.level == "error" {
			utils.LogError(testCase.message)
		} else if testCase.level == "debug" {
			utils.LogDebug(testCase.message)
		} else {
			t.Errorf("Unsupported log level")
		}

		testIndex++
	}

}

func TestRemoteHookFireDuringUnconfigureDoesNotPanic(t *testing.T) {
	hook := &utils.RemoteHook{}
	var calls atomic.Int32
	hook.Configure(mocks.NewMockRemoteLoggerEmitter(func(string, interface{}) error {
		calls.Add(1)
		return nil
	}))
	hook.Enabled(true)
	entry := logrus.NewEntry(logrus.New())
	entry.Message = "shutdown race fixture"

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if err := hook.Fire(entry); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 200; j++ {
			hook.Configure(nil)
			hook.Configure(mocks.NewMockRemoteLoggerEmitter(func(string, interface{}) error { return nil }))
		}
	}()
	wg.Wait()
	hook.Enabled(false)
	if calls.Load() < 0 {
		t.Fatal("unreachable")
	}
}
