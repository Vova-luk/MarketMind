package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	Server    ServerConfig    `yaml:"server"`
	GRPC      GRPCConfig      `yaml:"grpc"`
	API       APIConfig       `yaml:"api"`
	Kafka     KafkaConfig     `yaml:"kafka"`
	Scheduler SchedulerConfig `yaml:"scheduler"`
	Exchanges ExchangesConfig `yaml:"exchanges"`
}

type ServerConfig struct {
	Host            string        `yaml:"host"`
	Port            int           `yaml:"port"`
	ReadTimeout     time.Duration `yaml:"read_timeout"`
	WriteTimeout    time.Duration `yaml:"write_timeout"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

type GRPCConfig struct {
	Host            string        `yaml:"host"`
	Port            int           `yaml:"port"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

type APIConfig struct {
	Address        string        `yaml:"address"`
	RequestTimeout time.Duration `yaml:"request_timeout"`
}

type KafkaConfig struct {
	Brokers           string `yaml:"brokers"`
	PriceCheckedTopic string `yaml:"price_checked_topic"`
}

func (c KafkaConfig) BrokerList() []string {
	parts := strings.Split(c.Brokers, ",")
	brokers := make([]string, 0, len(parts))

	for _, broker := range parts {
		broker = strings.TrimSpace(broker)
		if broker != "" {
			brokers = append(brokers, broker)
		}
	}

	return brokers
}

type SchedulerConfig struct {
	Interval  time.Duration `yaml:"interval"`
	Disabled  bool          `yaml:"disabled"`
	Exchanges []string      `yaml:"exchanges"`
}

type ExchangesConfig struct {
	Binance ExchangeConfig `yaml:"binance"`
	Bybit   ExchangeConfig `yaml:"bybit"`
	OKX     ExchangeConfig `yaml:"okx"`
}

type RateLimiterConfig struct {
	TokensPerSecond int `yaml:"tokens_per_second"`
	Burst           int `yaml:"burst"`
}

type ExchangeConfig struct {
	BaseURL        string             `yaml:"base_url"`
	Timeout        time.Duration      `yaml:"request_timeout"`
	RetryDelay     time.Duration      `yaml:"retry_delay"`
	MaxAttempts    int                `yaml:"max_attempts"`
	Limiter        RateLimiterConfig  `yaml:"rate_limiter"`
	HistoryLimiter *RateLimiterConfig `yaml:"history_rate_limiter"`
}

func (c Config) Validate() error {
	if err := c.Server.Validate(); err != nil {
		return fmt.Errorf("server: %w", err)
	}
	if err := validateAddress(c.GRPC.Host, c.GRPC.Port); err != nil {
		return fmt.Errorf("grpc: %w", err)
	}
	if c.GRPC.ShutdownTimeout <= 0 {
		return fmt.Errorf("grpc shutdown_timeout must be positive")
	}
	if c.GRPC.Port == c.Server.Port {
		return fmt.Errorf("HTTP and gRPC ports must be different")
	}
	if strings.TrimSpace(c.Kafka.Brokers) == "" {
		return fmt.Errorf("Kafka brokers are required")
	}
	for _, broker := range strings.Split(c.Kafka.Brokers, ",") {
		if strings.TrimSpace(broker) == "" {
			return fmt.Errorf("Kafka brokers must not contain empty addresses")
		}
	}
	if strings.TrimSpace(c.Kafka.PriceCheckedTopic) == "" {
		return fmt.Errorf("Kafka price_checked_topic is required")
	}
	if c.Scheduler.Interval <= 0 {
		return fmt.Errorf("scheduler interval must be positive")
	}
	if !c.Scheduler.Disabled {
		if strings.TrimSpace(c.API.Address) == "" || c.API.RequestTimeout <= 0 {
			return fmt.Errorf("api.address and a positive api.request_timeout are required for the scheduler")
		}
		if c.Scheduler.Exchanges != nil && len(c.Scheduler.Exchanges) == 0 {
			return fmt.Errorf("scheduler.exchanges must contain at least one exchange")
		}
	}
	for _, exchange := range []struct {
		name     string
		cfg      ExchangeConfig
		minBurst int
	}{
		{"binance", c.Exchanges.Binance, 20},
		{"bybit", c.Exchanges.Bybit, 1},
		{"okx", c.Exchanges.OKX, 1},
	} {
		parsed, err := url.Parse(exchange.cfg.BaseURL)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("%s base_url must be an absolute HTTP or HTTPS URL", exchange.name)
		}
		if exchange.cfg.RetryDelay < 0 {
			return fmt.Errorf("%s retry_delay must not be negative", exchange.name)
		}
		if exchange.cfg.MaxAttempts < 1 {
			return fmt.Errorf("%s max_attempts must be at least 1", exchange.name)
		}
		if exchange.cfg.Timeout <= 0 {
			return fmt.Errorf("%s request_timeout must be positive", exchange.name)
		}
		if err := validateRateLimiter("exchanges."+exchange.name+".rate_limiter", exchange.cfg.Limiter, exchange.minBurst); err != nil {
			return err
		}
	}

	const okxHistoryLimiter = "exchanges.okx.history_rate_limiter"
	if c.Exchanges.OKX.HistoryLimiter == nil {
		return fmt.Errorf("%s is required", okxHistoryLimiter)
	}
	return validateRateLimiter(okxHistoryLimiter, *c.Exchanges.OKX.HistoryLimiter, 1)
}

func validateRateLimiter(path string, cfg RateLimiterConfig, minBurst int) error {
	if cfg.TokensPerSecond <= 0 {
		return fmt.Errorf("%s.tokens_per_second must be positive", path)
	}
	if cfg.Burst < minBurst {
		return fmt.Errorf("%s.burst must be at least %d", path, minBurst)
	}
	return nil
}

func (c ServerConfig) Validate() error {
	if err := validateAddress(c.Host, c.Port); err != nil {
		return err
	}
	if c.ReadTimeout <= 0 || c.WriteTimeout <= 0 || c.ShutdownTimeout <= 0 {
		return fmt.Errorf("server timeouts must be positive")
	}
	return nil
}

func validateAddress(host string, port int) error {
	if strings.TrimSpace(host) == "" {
		return fmt.Errorf("host is required")
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	return nil
}
