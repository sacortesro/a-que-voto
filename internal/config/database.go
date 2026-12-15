package config

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

// DatabaseURL returns DB_URL. When that is not set it reads the encrypted SSM
// parameter named by DB_URL_PARAMETER: on Lambda the connection string is never
// in the function's configuration, where anyone who can view the function sees it.
func DatabaseURL(ctx context.Context) (string, error) {
	if url := os.Getenv("DB_URL"); url != "" {
		return url, nil
	}
	name := os.Getenv("DB_URL_PARAMETER")
	if name == "" {
		return "", errors.New("DB_URL environment variable not set")
	}

	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return "", fmt.Errorf("load AWS config: %w", err)
	}
	out, err := ssm.NewFromConfig(cfg).GetParameter(ctx, &ssm.GetParameterInput{
		Name:           aws.String(name),
		WithDecryption: aws.Bool(true),
	})
	if err != nil {
		return "", fmt.Errorf("read SSM parameter %s: %w", name, err)
	}
	return aws.ToString(out.Parameter.Value), nil
}
