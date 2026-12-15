# Contributing

For working on nauron itself. Using nauron in a service needs none of this.

```bash
make check   # gofmt, vet and race tests in every module
make vuln    # govulncheck in every module
make tidy    # go mod tidy in every module
```

Integration tests run when these point at real services; otherwise they are skipped:

```bash
POSTGRES_TEST_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable \
RABBITMQ_TEST_URL=amqp://guest:guest@localhost:5672/ \
REDIS_TEST_ADDR=localhost:6379 \
make check
```

CI runs all of this on Go 1.26 and 1.27, with Postgres, RabbitMQ and Redis, for every pull request.

To release, run `make release V=v0.9.0`. It updates the modules to the new version, runs the checks and prints the tag commands.
