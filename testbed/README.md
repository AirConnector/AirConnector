# Docker testbed

This compose topology reproduces the SSH/SFTP test environments used by the
conformance suite:

- `target-ubuntu`: Ubuntu 22.04, OpenSSH, tmux, tar/zip/unzip (port 2222)
- `target-alpine`: Alpine 3.20, OpenSSH, deliberately no tmux/screen (port 2223)
- `target-screen`: Ubuntu 22.04, OpenSSH + screen, deliberately no tmux (port 2224)
- `airconnector-test`: single-binary build of this repository (port 18080)

All SSH targets use test-only account `acctest` / `AcTest!2345`.

```sh
docker compose -f testbed/docker-compose.yml up -d --build
```

Run host-side conformance tests:

```sh
AIRCONNECTOR_TEST_SSH=1 \
AIRCONNECTOR_TEST_SSH_HOST=127.0.0.1 \
AIRCONNECTOR_TEST_SSH_PORT=2222 \
AIRCONNECTOR_TEST_ALPINE_PORT=2223 \
AIRCONNECTOR_TEST_SCREEN_PORT=2224 \
AIRCONNECTOR_TEST_EXPECT_OS=ubuntu \
AIRCONNECTOR_TEST_EXPECT_OS_VERSION=22.04 \
CGO_ENABLED=1 go test -race -count=1 ./...
```

Run Playwright against the containerized application:

```sh
E2E_BASE_URL=http://127.0.0.1:18080 \
E2E_SSH_HOST=target-ubuntu E2E_SSH_PORT=22 \
cd web && npx playwright test --config=playwright.config.ts
```

Tear down:

```sh
docker compose -f testbed/docker-compose.yml down -v
```
