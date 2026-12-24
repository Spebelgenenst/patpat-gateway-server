package main

import (
	"log"
	"os"
	"sync/atomic"
	"time"
)

var (
	logger = log.New(os.Stdout, "", 0)
	// debugEnabled is checked before the arguments of debug messages are created, because every pat has one.
	debugEnabled atomic.Bool
)

const logTime = "2006-01-02 15:04:05"

func logInfo(format string, args ...any)  { logLine("INFO", format, args) }
func logWarn(format string, args ...any)  { logLine("WARN", format, args) }
func logError(format string, args ...any) { logLine("ERROR", format, args) }
func logDebug(format string, args ...any) {
	if debugEnabled.Load() {
		logLine("DEBUG", format, args)
	}
}

func logLine(level, format string, args []any) {
	logger.Printf(time.Now().Format(logTime)+" "+level+" "+format, args...)
}
