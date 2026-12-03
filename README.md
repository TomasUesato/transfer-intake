# transfer-intake

A serverless intake API for payment transfers, written in Go and deployed on AWS with SAM.

Clients submit a transfer and get an immediate `202 Accepted` with a status URL, instead of waiting for the transfer to be processed. This mirrors how payment systems usually accept work: acknowledge fast, persist durably, process asynchronously.

## Architecture

**Current (on `main`):**

```mermaid
flowchart LR
    C[Client] -->|POST /transfers| AG[API Gateway]
    AG --> L[Intake Lambda<br/>Go]
    L -->|PutItem<br/>status = PENDING| D[(DynamoDB<br/>transfers)]
    L -->|202 + status URL| C
```

**Target design (work in progress on the `wip-sqs` branch):**

```mermaid
flowchart LR
    C[Client] -->|POST /transfers<br/>Idempotency-Key| AG[API Gateway]
    AG --> L[Intake Lambda]
    L -->|conditional PutItem| D[(DynamoDB)]
    D -->|Streams| Q[SQS queue]
    Q --> P[Processor Lambda]
    P -->|status = COMPLETED / FAILED| D
    Q -->|after 3 failed receives| DLQ[Dead-letter queue]
    C -->|GET /transfers/id| AG
```

## API

### `POST /transfers`

Request:

```json
{
  "sender_id": 123,
  "receiver_id": 456,
  "amount": 10050,
  "currency": "USD"
}
```

Response `202 Accepted`:

```json
{
  "id": "6f1c2b0e-8a7d-4c1e-9b8a-2f3d4e5a6b7c",
  "status": "PENDING",
  "status_url": "/transfers/6f1c2b0e-8a7d-4c1e-9b8a-2f3d4e5a6b7c"
}
```

Errors: `400` if the body isn't valid JSON, `500` if the write to DynamoDB fails.

## Design decisions

- **Accept asynchronously (`202` + status URL).** The client isn't held open while the transfer is processed. Processing can be retried, slowed down or scaled without changing the API contract.
- **Amounts as integers.** `amount` is an `int64` in minor units (e.g. cents), so there's no floating-point rounding on money. <!-- TODO Tomás: confirm this is the intended convention -->
- **DynamoDB for transfer state.** Access is by transfer ID (key-value), it's serverless, and it supports conditional writes, which the idempotency design relies on.
- **Infrastructure as code with SAM.** The whole stack (API, function, table, IAM policies) is defined in `template.yaml` and deploys with one command.
- **Least-privilege IAM.** The intake function only gets CRUD access to its own table.

## Known trade-off: the dual-write problem

The planned flow writes the transfer to DynamoDB *and* publishes it to SQS. If those are two separate calls, a failure between them leaves a transfer stored as `PENDING` but never processed, and a client retry would create a duplicate.

Options I'm evaluating:

1. **DynamoDB Streams → SQS** (preferred): the intake only writes to DynamoDB; the stream publishes the change, so there's a single write.
2. **Transactional outbox:** write the transfer and an outbox record in one `TransactWriteItems`, with a relay publishing from the outbox.
3. **Idempotency keys:** a client-supplied `Idempotency-Key` stored with a conditional write (`attribute_not_exists`), so retries return the original transfer instead of creating a new one. This is needed regardless of which option is chosen above.

## Running it

Requirements: Go 1.24+, AWS SAM CLI, Docker (for local runs), AWS credentials.

```bash
make            # sam build
sam deploy      # uses samconfig.toml (stack: transfer-intake, region: us-east-1)
```

Local API (still writes to the DynamoDB table in your AWS account):

```bash
sam local start-api
curl -X POST http://localhost:3000/transfers \
  -H "Content-Type: application/json" \
  -d '{"sender_id":123,"receiver_id":456,"amount":10050,"currency":"USD"}'
```

## Roadmap

- [x] `POST /transfers` → Lambda (Go) → DynamoDB, `202` + status URL
- [ ] Input validation (positive amount, ISO 4217 currency, sender ≠ receiver)
- [ ] Read table name from `TABLE_NAME` instead of hardcoding it
- [ ] Unit tests with the AWS clients behind interfaces (mocked)
- [ ] Idempotency keys with conditional writes
- [ ] SQS + processor Lambda + dead-letter queue
- [ ] `GET /transfers/{id}` status endpoint
- [ ] Structured logging without sensitive payload fields
- [ ] Load test and results
