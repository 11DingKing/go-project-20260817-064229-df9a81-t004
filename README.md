# EuroAutoFund — 欧洲汽车产业电动化转型专项扶持资金协同管理后端

A production-grade Go HTTP backend service that manages subsidy fund allocation
for the European automotive industry's electrification transition. It connects
three roles — fund managers, applying enterprises (OEMs, parts suppliers, battery
suppliers), and review experts — with a full lifecycle from batch creation
through ranking, waitlist cascade, and milestone-based disbursement.

## Roles and Capabilities

| Role | Actions |
|------|---------|
| Fund Manager | Create batches, set quotas, close/rank batches, top up funds, verify projects, manual disbursement override, audit query |
| Enterprise | Submit transformation projects with employment/capacity commitments, withdraw, report progress |
| Expert | Score projects, submit funding recommendations |

## Key Business Flows

1. **Batch creation** — Fund manager creates a batch with total quota, deadline, and regional balance cap.
2. **Project submission** — Enterprises submit projects with employment and capacity commitments.
3. **Expert review** — Experts score projects (0-100) and recommend funding.
4. **Ranking and allocation** — After deadline, projects are ranked by average score. Funds are allocated subject to total quota and regional balance (no single region exceeds the cap). Unfunded projects enter a waitlist.
5. **Waitlist cascade** — When a funded project is withdrawn or fails verification, its quota is released and the highest-scoring waitlisted project is promoted (if it fits the regional balance).
6. **Milestone disbursement** — Funded projects receive disbursements in three milestones (30% / 30% / 40%). Each disbursement is verified against the enterprise progress report before payment. Failed payments support retry (up to 3 attempts) and manual override.

## API Endpoints

### Authentication
- `POST /api/login` — Login with user_id, returns Bearer token

### Batches (Fund Manager)
- `POST /api/batches` — Create batch
- `GET /api/batches` — List all batches
- `GET /api/batches/{id}` — Get batch detail
- `POST /api/batches/{id}/close` — Close batch for submissions
- `POST /api/batches/{id}/rank` — Rank and allocate funds
- `POST /api/batches/{id}/topup` — Add funds to the pool

### Projects
- `POST /api/projects` — Submit project (Enterprise)
- `GET /api/projects` — List projects (filtered by role)
- `GET /api/projects/{id}` — Get project detail
- `POST /api/projects/{id}/withdraw` — Withdraw project (Enterprise)
- `POST /api/projects/{id}/verify` — Verify project pass/fail (Fund Manager)
- `POST /api/projects/{id}/progress` — Report progress (Enterprise)

### Reviews (Expert)
- `POST /api/projects/{id}/reviews` — Submit review
- `GET /api/projects/{id}/reviews` — List reviews

### Disbursements
- `GET /api/projects/{id}/disbursements` — List disbursements
- `POST /api/projects/{id}/disbursements/{did}/verify` — Verify milestone
- `POST /api/projects/{id}/disbursements/{did}/pay` — Execute payment
- `POST /api/projects/{id}/disbursements/{did}/retry` — Retry failed payment
- `POST /api/projects/{id}/disbursements/{did}/manual` — Manual override (Fund Manager)

### Audit (Fund Manager)
- `GET /api/audit` — Query audit logs with filters
- `GET /api/audit/summary` — Audit statistics

## Default Users

| User ID | Role | Enterprise |
|---------|------|------------|
| `fm-1` | Fund Manager | — |
| `ent-oem-1` | Enterprise | OEM |
| `ent-parts-1` | Enterprise | Parts |
| `ent-batt-1` | Enterprise | Battery |
| `exp-1`, `exp-2`, `exp-3` | Expert | — |

## Input/Output

All monetary amounts are in cents (int64). Progress is a float 0-1. Timestamps use RFC 3339. Responses are JSON.

## Running

### Local

```bash
go run ./cmd/server
```

The server listens on port 59027 by default. Set `PORT` to override. Set `DB_PATH` to change the persistence file (default `/tmp/euroautofund.json`).

### Docker

```bash
docker build -t euroautofund .
docker run -p 59027:59027 euroautofund
```

For multi-arch builds (amd64 + arm64):

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t euroautofund .
```

### Quick Test

```bash
# Login as fund manager
TOKEN=$(curl -s -X POST http://localhost:59027/api/login \
  -d '{"user_id":"fm-1"}' | jq -r .token)

# Create a batch
curl -s -X POST http://localhost:59027/api/batches \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"name":"2026 EV Transition","total_quota":1000000000,"deadline":"2027-12-31T23:59:59Z","regional_balance_cap":0.4}'
```

## Testing

```bash
go test -timeout=120s -count=1 ./...
```

## Build and Verify

```bash
go fmt ./...
go mod tidy
go mod verify
go list -mod=readonly -m all
go build ./...
go test -timeout=120s -count=1 ./...
```
