package logsafe

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"unicode"
)

const Redacted = "[REDACTED]"

type Field struct {
	Key   string
	Value any
}

type Options struct {
	Level   slog.Level
	Secrets []string
}

type Logger struct {
	logger  *slog.Logger
	secrets []string
}

func New(writer io.Writer, options Options) *Logger {
	if writer == nil {
		writer = io.Discard
	}
	secrets := make([]string, 0, len(options.Secrets))
	for _, secret := range options.Secrets {
		if secret = strings.TrimSpace(secret); secret != "" {
			secrets = append(secrets, secret)
		}
	}
	handler := slog.NewJSONHandler(writer, &slog.HandlerOptions{Level: options.Level})
	return &Logger{logger: slog.New(handler), secrets: secrets}
}

func (l *Logger) Info(ctx context.Context, message string, fields ...Field) {
	l.log(ctx, slog.LevelInfo, message, fields...)
}

// Warn records recoverable failures with the same redaction as Error.
func (l *Logger) Warn(ctx context.Context, message string, fields ...Field) {
	l.log(ctx, slog.LevelWarn, message, fields...)
}

func (l *Logger) Error(ctx context.Context, message string, fields ...Field) {
	l.log(ctx, slog.LevelError, message, fields...)
}

func (l *Logger) log(ctx context.Context, level slog.Level, message string, fields ...Field) {
	if ctx == nil {
		ctx = context.Background()
	}
	attributes := make([]slog.Attr, 0, len(fields))
	for _, field := range fields {
		value := l.sanitizeValue(field.Key, field.Value)
		attributes = append(attributes, slog.Any(field.Key, value))
	}
	l.logger.LogAttrs(ctx, level, l.redactKnownSecrets(message), attributes...)
}

func (l *Logger) sanitizeValue(key string, value any) any {
	if IsSensitiveKey(key) {
		return Redacted
	}
	switch typed := value.(type) {
	case string:
		return l.redactKnownSecrets(typed)
	case error:
		return l.redactKnownSecrets(typed.Error())
	case map[string]any:
		redacted := make(map[string]any, len(typed))
		for nestedKey, nestedValue := range typed {
			redacted[nestedKey] = l.sanitizeValue(nestedKey, nestedValue)
		}
		return redacted
	default:
		return value
	}
}

func (l *Logger) redactKnownSecrets(value string) string {
	for _, secret := range l.secrets {
		value = strings.ReplaceAll(value, secret, Redacted)
	}
	return value
}

func IsSensitiveKey(key string) bool {
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, key)
	sensitive := []string{
		"password", "passwd", "token", "authorization", "secret", "credential",
		"captcha", "verificationcode", "cookie", "privatekey", "accesskey",
	}
	for _, marker := range sensitive {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func SafeErrorType(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%T", err)
}
