# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## ĐÓNG GÓI DOCKERFILE & DOCKER COMPOSE CHO 2 BACKEND (GO CRYPTO ENGINE & .NET MANAGEMENT + DBMIGRATOR) CHUẨN DOKPLOY CI/CD

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-12-01-BACKEND-DOCKER-DOKPLOY`
* **File Kế Hoạch:** `docs/plans/active/2026-12-01-backend-dockerfiles-and-compose.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã triển khai và kiểm chứng biên dịch/test cục bộ; Docker build sẽ chạy trực tiếp trên host Dokploy)*
* **Mức Độ Ưu Tiên:** `HIGH` (Đóng gói container cho 2 backend kèm Test Gate CI/CD trên Dokploy)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `Dockerfile` (multi-stage + Test Gate `go vet` / `go test -race`), `.dockerignore`.
  - `src/management/` — `Dockerfile` (multi-stage + Test Gate `dotnet build` / `dotnet test`, 2 target `host` & `migrator`), `.dockerignore`, và bổ sung endpoint `GET /health` trong `QuickSign.HttpApi.Host/Configuration/HostConfigurationExtensions.cs`.
  - Root (`./`) — `docker-compose.yml` (cho `db-migrator`, `crypto-engine`, `management`, chuẩn Dokploy `dokploy-network`) và `.env.docker.example`.

---

## 2. Phân Tích Thiết Kế
1. **Test Gate CI/CD ngay trong `Dockerfile` (cho Dokploy Webhook):**
   * `src/crypto-engine/Dockerfile`: stage `builder` (`golang:1.27-alpine`, `GOTOOLCHAIN=auto`) cache `go.mod`/`go.sum`, copy source và chạy `go vet ./... && CGO_ENABLED=1 go test -race ./...` trước khi biên dịch static binary `CGO_ENABLED=0` sang runtime `alpine:3.21` (non-root user `quicksign`).
   * `src/management/Dockerfile`: stage `build` (`mcr.microsoft.com/dotnet/sdk:10.0`) cache restore cho `QuickSign.sln`, chạy `dotnet build -c Release` + `dotnet test` toàn bộ 3 test projects (`Domain.Tests`, `Application.Tests`, `Infrastructure.Tests`) **1 lần duy nhất**, sau đó tách ra 2 runtime target:
     - `migrator` (`mcr.microsoft.com/dotnet/runtime:10.0`) chạy `QuickSign.DbMigrator.dll` và thoát code `0` khi thành công.
     - `host` (`mcr.microsoft.com/dotnet/aspnet:10.0`) chạy `QuickSign.HttpApi.Host.dll` trên cổng `8080` (non-root `$APP_UID`, có `curl` phục vụ healthcheck).
   * Bất kỳ test nào fail đều làm `docker compose build` dừng trước khi thay thế container đang chạy.
2. **Healthcheck cho `.NET` & Ordering trong `docker-compose.yml`:**
   * Hiện `QuickSign.HttpApi.Host` đã miễn trừ `/health` khỏi Rate Limiter (`HostConfigurationExtensions.cs`) nhưng chưa map route `GET /health`. Bổ sung `app.MapGet("/health", ...)` để Docker Compose kiểm tra trạng thái container.
   * Trong `docker-compose.yml`:
     - `db-migrator` dùng `restart: "no"`.
     - `crypto-engine` và `management` phụ thuộc `db-migrator` với `condition: service_completed_successfully`.
     - `management` đợi `crypto-engine` (`condition: service_healthy`) và gọi gRPC qua mạng nội bộ `quicksign-internal` (`http://crypto-engine:50051`).
     - Cổng gRPC `50051` chỉ mở nội bộ (`expose`), không publish ra host.
     - Nối `crypto-engine` và `management` vào mạng `dokploy-network` (`external: true`) để Traefik của Dokploy định tuyến HTTP (`50052` và `8080`).

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| .NET Health Endpoint | `[MODIFY]` | `src/management/src/QuickSign.HttpApi.Host/Configuration/HostConfigurationExtensions.cs` | Thêm `app.MapGet("/health", ...)` trả `200 OK` JSON |
| Go Docker Build | `[NEW]` | `src/crypto-engine/Dockerfile`, `src/crypto-engine/.dockerignore` | Multi-stage Dockerfile có Test Gate (`go vet` + `go test -race`) và runtime Alpine non-root |
| .NET Docker Build | `[NEW]` | `src/management/Dockerfile`, `src/management/.dockerignore` | Multi-stage Dockerfile có Test Gate (`dotnet test`) với 2 targets `migrator` & `host` |
| Compose & Env Mẫu | `[NEW]` | `docker-compose.yml`, `.env.docker.example` | Khai báo 3 services (`db-migrator`, `crypto-engine`, `management`) chuẩn Dokploy |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới.

---

## 5. Performance & Background Offloading
* Dùng `# syntax=docker/dockerfile:1` với `--mount=type=cache` cho `/go/pkg/mod`, `/root/.cache/go-build`, và `/root/.nuget/packages` giúp rút ngắn thời gian rebuild trên Dokploy.
* Tách `.dockerignore` loại bỏ `.env`, `bin/`, `obj/`, `.vs/` khỏi build context.

---

## 6. Execution Checklist
- [x] **Bước 0:** Khởi tạo plan `IN_PROGRESS` theo yêu cầu triển khai trực tiếp của người dùng.
- [x] **Bước 1:** Thêm `GET /health` vào `HostConfigurationExtensions.cs`.
- [x] **Bước 2:** Tạo `.dockerignore` và `Dockerfile` cho `src/crypto-engine` và `src/management`.
- [x] **Bước 3:** Tạo `docker-compose.yml` và `.env.docker.example` ở thư mục gốc.
- [x] **Bước 4:** Kiểm tra biên dịch/test `.NET` (`Release` + 97 tests pass) & `Go` (`go vet ./...` + `go test ./...` pass). *(Lưu ý: máy Windows hiện tại chưa cài `docker` CLI nên chưa chạy `docker compose config` / `docker build` cục bộ; phần này sẽ kiểm chứng trực tiếp trên Dokploy/Docker host).*
- [x] **Bước 5:** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Build & Test** | Chạy `dotnet build -c Release` & `dotnet test` + `go vet` & `go test` | Pass 100%, 0 lỗi |
| **Compose Validation** | Chạy `docker compose --env-file .env.docker.example config` | Parse thành công, không thiếu biến/cú pháp, port `50051` chỉ ở `expose` |
| **Healthcheck** | Endpoint `GET /health` trên `.NET` và `Go` | Trả `200 OK` JSON và miễn trừ rate-limiting |
