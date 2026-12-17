# SeeAlso: common tasks. `make help` lists them.
.PHONY: help db web run dev-web test smoke

help:
	@echo "make db       start the development services in Docker: Postgres, RustFS (S3 for large files), Kroki (diagrams)"
	@echo "make web      install and build the web app into web/dist"
	@echo "make run      build the web app, then run the server on http://localhost:7480 with development sign-in"
	@echo "make dev-web  run the web app with live reload on http://localhost:5173 (needs 'make run' in another terminal)"
	@echo "make test     run the Go tests and the editor tests"
	@echo "make smoke    run the browser check against a fresh database (needs Google Chrome)"

db:
	docker compose up -d --wait

web/node_modules: web/package.json
	cd web && npm install --no-fund --no-audit
	@touch web/node_modules

web: web/node_modules
	cd web && npm run build

# The development services from docker-compose.yml.
DEV_ENV = SEEALSO_DEV_LOGIN=true \
	SEEALSO_S3_ENDPOINT=http://127.0.0.1:55491 SEEALSO_S3_BUCKET=seealso \
	SEEALSO_S3_ACCESS_KEY=seealso SEEALSO_S3_SECRET_KEY=seealso-dev-only \
	SEEALSO_KROKI_URL=http://127.0.0.1:55493

# Settings in .env.local, if the file exists, replace the development defaults
# above (for example a real S3 bucket). Keep that file private.
run: db web
	$(DEV_ENV) sh -c 'set -a; if [ -f .env.local ]; then . ./.env.local; fi; set +a; exec go run ./cmd/seealso'

dev-web: web/node_modules
	cd web && npm run dev

test: db web/node_modules
	go test ./...
	cd web && npm run typecheck && npm test

smoke: db web/node_modules
	./scripts/smoke.sh
