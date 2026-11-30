# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## RATE-LIMIT: GIỚI HẠN TẦN SUẤT HIỆU NĂNG CAO THEO IP & TÁCH RIÊNG NHÓM VERIFY

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-30-RATE-LIMITING-IP-PARTITIONED`
* **File Kế Hoạch:** `docs/plans/active/2026-11-30-rate-limiting-ip-partitioned.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa chỉnh sửa mã nguồn)*
* **Mức Độ Ưu Tiên:** `HIGH` (Chống spam/DoS cho endpoint công khai Verify, chống brute-force Auth `.NET`, đảm bảo chặn đúng IP thật sau proxy/BFF)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `internal/config/config.go`, `.env.example`, `internal/adapters/inbound/http/http_helpers.go`, `rate_limiter.go` (mới), `router.go`, `cmd/server/main.go`, và unit tests (`tests/unit/rate_limiter_test.go`, `tests/unit/http_helpers_test.go`).
  - `src/management/` — `QuickSign.HttpApi.Host/Configuration/RateLimitingOptions.cs` (mới), `ClientIpResolver.cs` (mới), `HostConfigurationExtensions.cs`, `appsettings.json`, và unit tests (`test/QuickSign.Application.Tests/` hoặc `QuickSign.HttpApi.Host` tests).
  - `src/web/` — `src/app/api/auth/login/route.ts`, `src/app/api/auth/refresh/route.ts` (forward IP client thật qua `X-Forwarded-For` sang `.NET`).

---

## 2. Phân Tích Thiết Kế & Kiến Trúc

1. **Tách riêng Rate Limit cho Verify & Phân tách Bucket theo IP:**
   * **Go Crypto Engine (`:50052`):** Tách thành **3 bucket độc lập** theo `(bucket, clientIP)`:
     - `verify-file` (`POST /api/v1/verify/file`): mặc định `30 req/phút`, burst `10` (bảo vệ CPU/I/O đọc PDF & SHA-256).
     - `verify-code` (`GET /api/v1/verify/code/{documentCode}`): mặc định `60 req/phút`, burst `20` (tách riêng để spam tra cứu QR không ảnh hưởng upload file verify).
     - `sign-download` (`POST /api/v1/sign/pdf`, `POST /api/v1/sign/json`, `GET /api/v1/documents/{id}/download`): mặc định `60 req/phút`, burst `20` (cô lập hoàn toàn khỏi luồng Verify công khai).
     - `GET /health` và `/swagger/*`: miễn giới hạn.
   * **.NET Management Service (`:5001`):** Dùng `AddRateLimiter` (`GlobalLimiter`) đặt ngay sau `UseCors()` và trước `UseAuthentication()` với **2 bucket độc lập** theo `(bucket, clientIP)`:
     - `auth` (`/api/v1/auth/login`, `/api/v1/auth/register`, `/api/v1/auth/refresh`): mặc định `15 req/phút`, burst `5`.
     - `api` (các API quản lý còn lại): mặc định `120 req/phút`, burst `30`.
     - `/health` và `/swagger`: miễn giới hạn.
2. **Hiệu năng cao (In-Memory Sharded / Partitioned Token Bucket):**
   * **Go:** Tự cài đặt `ShardedRateLimiter` dùng **64 shards** (hash FNV-1a trên key `bucket:ip`), mỗi shard có `sync.Mutex` riêng + background sweeper dọn bucket hết hạn (`Stop()`/`Close()` khi shutdown). Không gọi Redis trên hot-path (độ trễ cỡ nanosecond, 0 network hop).
   * **.NET 10:** Dùng `PartitionedRateLimiter.Create<HttpContext, string>` tích hợp sẵn của `System.Threading.RateLimiting` với `TokenBucketRateLimiter` (`AutoReplenishment = true`).
3. **Trích xuất chính xác Client IP thật (Anti-Spoofing):**
   * **Go (`ClientIPExtractor` trong `http_helpers.go`):** Chỉ tin cậy `CF-Connecting-IP`, `X-Forwarded-For` (quét phải-qua-trái bỏ qua `TRUSTED_PROXY_CIDRS`), `X-Real-IP` khi kết nối TCP trực tiếp thuộc `TRUSTED_PROXY_CIDRS` (fail-closed nếu rỗng).
   * **`.NET` (`ClientIpResolver`):** Logic tương đương — kiểm tra `HttpContext.Connection.RemoteIpAddress` thuộc `RateLimiting:TrustedProxyCidrs` (mặc định loopback `127.0.0.1/8`, `::1/128` cho Next.js BFF nội bộ) trước khi đọc `CF-Connecting-IP` / `X-Forwarded-For` / `X-Real-IP`.
   * **Next.js BFF (`login/route.ts`, `refresh/route.ts`):** Đọc IP client từ `cf-connecting-ip` / `x-forwarded-for` / `x-real-ip` và chuyển tiếp qua `X-Forwarded-For` sang `.NET`, tránh gộp chung mọi người dùng vào IP `127.0.0.1`.
4. **Chuẩn Response `429` theo `AGENT.md` §3.1:**
   * Trả `HTTP 429` với JSON `{ "errorCode": "RATE_LIMIT_EXCEEDED", "httpStatus": 429, "timestamp": "..." }` (và `traceId` ở `.NET`), kèm header `Retry-After` (giây), `X-RateLimit-Limit`, `X-RateLimit-Remaining`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Go Rate Limiter | `[NEW]` | `src/crypto-engine/internal/adapters/inbound/http/rate_limiter.go` | `ShardedRateLimiter` (64 shards, Token Bucket, background cleanup, middleware) |
| Go Config & IP | `[MODIFY]` | `src/crypto-engine/internal/config/config.go`, `.env.example`, `http_helpers.go`, `router.go`, `cmd/server/main.go` | Thêm config ngưỡng `RATE_LIMIT_*`; hỗ trợ `CF-Connecting-IP` trong `ClientIPExtractor`; gắn limiter riêng cho `verify-file`, `verify-code`, `sign-download` |
| .NET Rate Limiter & IP | `[NEW]` / `[MODIFY]` | `QuickSign.HttpApi.Host/Configuration/RateLimitingOptions.cs` (`[NEW]`), `ClientIpResolver.cs` (`[NEW]`), `HostConfigurationExtensions.cs`, `appsettings.json` | Thêm `ClientIpResolver` (fail-closed theo `TrustedProxyCidrs`), cấu hình `AddRateLimiter` + `UseRateLimiter()` sau `UseCors()` |
| Next.js BFF | `[MODIFY]` | `src/web/src/app/api/auth/login/route.ts`, `src/web/src/app/api/auth/refresh/route.ts` | Forward IP client thật qua header `X-Forwarded-For` khi gọi `.NET /api/v1/auth/*` |
| Unit Tests | `[NEW]` / `[MODIFY]` | `src/crypto-engine/tests/unit/rate_limiter_test.go`, `http_helpers_test.go`, `src/management/test/QuickSign.Application.Tests/...` | Test tách bucket `verify-file` / `verify-code` / `sign`, test chống giả mạo IP, test concurrent race (`-race`), test `.NET` `429 RATE_LIMIT_EXCEEDED` |

---

## 4. Error Codes Impact
* Tái sử dụng mã lỗi `RATE_LIMIT_EXCEEDED` (`HTTP 429`) đã đăng ký sẵn trong `docs/error_codes.md`, `QuickSignDomainErrorCodes.cs`, và `src/web/src/locales/{vi,en}/errors.json`. Không phát sinh mã lỗi mới.

---

## 5. Performance & Background Offloading
* **Zero network RTT on hot-path:** Go `ShardedRateLimiter` dùng 64 shards + FNV-1a hash + `sync.Mutex` theo shard; `.NET` dùng `PartitionedRateLimiter` in-memory.
* **Memory bounding:** Go chạy goroutine dọn các IP bucket không hoạt động định kỳ (`Stop()` khi graceful shutdown); `.NET` `PartitionedRateLimiter` tự thu hồi partition rỗi.
* **Auth CPU protection:** Middleware rate limit đặt trước bước verify JWT (cả Go và `.NET`) để chặn flood trước khi tốn CPU kiểm tra chữ ký JWT.

---

## 6. Execution Checklist
- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (Go Crypto Engine):** Tạo `rate_limiter.go` (64-shard Token Bucket), bổ sung `CF-Connecting-IP` vào `ClientIPExtractor`, thêm env `RATE_LIMIT_*` vào `config.go`/`.env.example`, gắn riêng middleware cho `verify-file`, `verify-code`, `sign-download` trong `router.go` & `main.go`.
- [ ] **Bước 2 (.NET Management & Web BFF):** Tạo `RateLimitingOptions.cs` & `ClientIpResolver.cs`, cấu hình `AddRateLimiter` + `UseRateLimiter()` trong `HostConfigurationExtensions.cs` & `appsettings.json`; forward `X-Forwarded-For` trong `login/route.ts` & `refresh/route.ts`.
- [ ] **Bước 3 (Testing & Verification):**
  - Go: `go vet ./...` và `go test -race ./...`
  - .NET: `dotnet build QuickSign.sln -c Release` (0 warning, 0 error) và `dotnet test`
  - Next.js: `npm run lint`, `npm run typecheck`, `npm run test`
- [ ] **Bước 4 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Verify Isolation** | IP `1.2.3.4` gửi quá burst/quota tới `POST /api/v1/verify/file` | `verify/file` trả `429 RATE_LIMIT_EXCEEDED` + `Retry-After`; cùng IP đó gọi `GET /api/v1/verify/code/...` và `POST /api/v1/sign/json` vẫn `200 OK` |
| **Verify Code Isolation** | IP `1.2.3.4` spam `GET /api/v1/verify/code/DOC-1` vượt ngưỡng | Trả `429 RATE_LIMIT_EXCEEDED`, nhưng IP `5.6.7.8` vẫn gọi bình thường |
| **Anti-Spoofing IP** | Client không nằm trong `TRUSTED_PROXY_CIDRS` gửi giả mạo `X-Forwarded-For: 9.9.9.9` hoặc `CF-Connecting-IP: 9.9.9.9` | Cả Go & `.NET` bỏ qua header giả, chặn đúng theo `RemoteAddr` |
| **Trusted Proxy & BFF** | Proxy tin cậy gửi `CF-Connecting-IP` / `X-Forwarded-For` qua Next.js BFF tới `.NET /api/v1/auth/login` | `.NET` đếm limit theo IP thật từng user (không gộp chung `127.0.0.1`), trả `429 RATE_LIMIT_EXCEEDED` khi vượt 15 req/phút |
| **Concurrency (`-race`)** | 100 goroutines bắn song song vào `ShardedRateLimiter` + gọi `Stop()` | Pass `go test -race` không race condition, không panic |
