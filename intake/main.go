package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/google/uuid"
)

type TransferRequest struct {
	SenderID   int64  `json:"sender_id" dynamodbav:"sender_id"`
	ReceiverID int64  `json:"receiver_id" dynamodbav:"receiver_id"`
	Amount     int64  `json:"amount" dynamodbav:"amount"`
	Currency   string `json:"currency" dynamodbav:"currency"`
}

type Transfer struct {
	TransferRequest
	ID     string `json:"id" dynamodbav:"id"`
	Status string `json:"status" dynamodbav:"status"`
}

type TransferResponse struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	StatusURL string `json:"status_url"`
}

const (
	StatusPending   = "PENDING"
	StatusCompleted = "COMPLETED"
	StatusFailed    = "FAILED"
)

var dynamoClient *dynamodb.Client
var sqsClient *sqs.Client

func handler(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	body := request.Body
	fmt.Println("req.body:", body)

	_, err := dynamoClient.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: aws.String("transfer-intake-transfers")})
	if err != nil {
		fmt.Printf("Table not found\n")
	} else {
		fmt.Printf("Table found\n")
	}

	var transferReq TransferRequest
	err = json.Unmarshal([]byte(body), &transferReq)
	if err != nil {
		return events.APIGatewayProxyResponse{
			Body:       "Bad Request",
			StatusCode: 400,
		}, nil
	}

	validateRequest(transferReq)

	var transfer Transfer
	transferID := uuid.NewString()
	transfer.ID = transferID
	transfer.Status = StatusPending
	transfer.SenderID = transferReq.SenderID
	transfer.ReceiverID = transferReq.ReceiverID
	transfer.Amount = transferReq.Amount
	transfer.Currency = transferReq.Currency
	fmt.Println(transfer)

	marshalBody, _ := attributevalue.MarshalMap(transfer)
	fmt.Println("marshalBody: ", marshalBody)

	_, err = dynamoClient.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String("transfer-intake-transfers"),
		Item:      marshalBody,
	})

	var statusCode int
	var response TransferResponse
	if err != nil {
		statusCode = 500
		fmt.Println("Error putting item\n", err)
	} else {
		response.ID = transferID
		statusCode = 202
		response.Status = StatusPending
		response.StatusURL = "/transfers/" + transferID
		fmt.Print("Item inserted into DynamoDB")

		_, err = sqsClient.SendMessage(ctx, transferID)
		if (err != nil) {
			statusCode = 500
		}
	}

	responseBody, _ := json.Marshal(response)

	return events.APIGatewayProxyResponse{
		Body:       string(responseBody),
		StatusCode: statusCode,
		Headers:    map[string]string{"Content-Type": "application/json"},
	}, nil
}

func validateRequest(payload TransferRequest) bool {

	return true
}

func init() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		panic(err)
	}
	dynamoClient = dynamodb.NewFromConfig(cfg)
	sqsClient = sqs.NewFromConfig(cfg)
}

func main() {
	lambda.Start(handler)
}
