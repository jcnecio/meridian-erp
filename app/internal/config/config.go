package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr        string
	DatabaseURL string
	Seed        bool
	DataDir     string
	S3          S3
}

// S3 configures object storage. When Endpoint or Bucket is set the app uses
// S3/MinIO; otherwise it falls back to a local filesystem directory.
type S3 struct {
	Endpoint     string
	Region       string
	Bucket       string
	AccessKey    string
	SecretKey    string
	UsePathStyle bool
}

func (s S3) Enabled() bool {
	return s.Endpoint != "" || s.Bucket != ""
}

func FromEnv() Config {
	return Config{
		Addr:        env("ERP_ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		Seed:        envBool("ERP_SEED", true),
		DataDir:     env("ERP_DATA_DIR", "./data"),
		S3: S3{
			Endpoint:     os.Getenv("S3_ENDPOINT"),
			Region:       env("S3_REGION", "us-east-1"),
			Bucket:       os.Getenv("S3_BUCKET"),
			AccessKey:    os.Getenv("S3_ACCESS_KEY_ID"),
			SecretKey:    os.Getenv("S3_SECRET_ACCESS_KEY"),
			UsePathStyle: envBool("S3_USE_PATH_STYLE", true),
		},
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
