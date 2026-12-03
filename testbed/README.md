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

## 多实例隔离测试床

`docker-compose.multi.yml` 同时启动两套完全隔离的栈（独立网络/卷/主密钥），用于验证多实例部署的互不干扰与越权边界。详见 [docs/TEST-REPORT.md](../docs/TEST-REPORT.md) 第 7 节。

```bash
docker compose -f docker-compose.multi.yml up -d --build
AIRCONNECTOR_MULTI_TEST=1 go test -count=1 -run 'TestMultiInstance|TestPerf' ../
```

| 栈 | 应用 | 目标机 ubuntu/alpine/screen |
| --- | --- | --- |
| A | :18080 | :2222 / :2223 / :2224 |
| B | :28080 | :3222 / :3223 / :3224 |
