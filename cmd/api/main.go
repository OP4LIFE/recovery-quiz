// Command api is the quiz API as an AWS Lambda function behind an API
// Gateway HTTP API (payload format 2.0). It wires api.Handler to the
// DynamoDB session store; all behaviour lives in internal/.
//
// Environment:
//
//	TABLE_NAME         the sessions table (required)
//	DYNAMODB_ENDPOINT  optional endpoint override, e.g. DynamoDB Local for
//	                   sam local start-api
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"recoveryquiz/internal/api"
	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
	"recoveryquiz/internal/session/dynamo"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	table := os.Getenv("TABLE_NAME")
	if table == "" {
		log.Error("TABLE_NAME is not set")
		os.Exit(1)
	}
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Error("loading AWS config", "error", err)
		os.Exit(1)
	}
	client := dynamodb.NewFromConfig(cfg, func(o *dynamodb.Options) {
		if ep := os.Getenv("DYNAMODB_ENDPOINT"); ep != "" {
			o.BaseEndpoint = aws.String(ep)
		}
	})
	svc := session.NewService(dynamo.New(client, table), quiz.DefaultBank())
	lambda.Start(adapt(api.NewHandler(svc, log)))
}
