# casino-backend

Backend for the casino test project — Go (Gin) + Postgres. Games: Candy Cascade,
Blazing Fruits.

## Run the whole stack with Docker

Everything (Postgres + backend + the React frontend, built and served by nginx)
runs from one command. The frontend repo must be checked out next to this one at
`../casino-frontend`.

```bash
make up      # build images, start the stack, seed the demo account
make logs    # follow the logs
make down    # stop (keeps the database)
make clean   # stop and wipe the database
make help    # list every target
```

Then open:

| What      | URL                          |
|-----------|------------------------------|
| Frontend  | http://localhost:3000        |
| Backend   | http://localhost:8080        |
| Postgres  | localhost:5433 (`casino` db) |

Log in with the seeded demo account: **demo@crown.test** / **demo12345**.

> The container ports (8080, 3000) match local dev, so stop any local
> `go run .` / `npm run dev` before `make up` or those ports will be taken.
> The database is exposed on **5433** to avoid clashing with a local Postgres.

Secrets (`JWT_SECRET`, Stripe keys) are read from a local `.env` if present via
compose substitution; otherwise sensible demo defaults are used.

## Run without Docker

Backend needs a local Postgres and a `.env` (see `.env.example`):

```bash
go run .              # starts the API on :8080
go run ./cmd/seed     # optional: create the demo account
go test ./...         # run the test suite
```
