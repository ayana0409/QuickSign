# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-7: XỬ LÝ NIL-INTERFACE PANIC KHI REDIS MẤT KẾT NỐI & BẢO MẬT gRPC SERVER (GO CRYPTO ENGINE)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-7-GO-REDIS-NIL-AND-GRPC-AUTH`
* **File Kế Hoạch:** `docs/plans/archived/2026-11-28-fix-7-go-redis-nil-panic-and-grpc-auth.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã hoàn thành, kiểm thử Go & .NET PASS 100% và lưu trữ)*
* **Mức Độ Ưu Tiên:** `CRITICAL` (Chống crash dịch vụ và ngăn truy cập trái phép xóa khóa Vault / file S3 qua gRPC)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `cmd/server/main.go`, `internal/config/config.go`, `internal/adapters/inbound/grpc/auth_interceptor.go`, `.env.example`, `.env`, và unit tests (`grpc_auth_interceptor_test.go`, `verification_service_test.go`).
  - `src/management/` — `src/QuickSign.Infrastructure/Cryptography/CryptoEngineGrpcService.cs`, `appsettings.Development.json`, và `CryptoEngineGrpcServiceTests.cs`.

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Typed Nil Interface khi Redis chết lúc khởi động:**
   * Tại `main.go`, biến `var redisCache *redis.RedisAuthCacheAdapter` giữ con trỏ `nil` có kiểu cụ thể khi Redis ping thất bại, gây typed-nil khi gán vào `ports.AuthCachePort`.
   * **Giải pháp:** Khai báo biến kiểu interface `var authCache ports.AuthCachePort` tại `main.go` và chỉ gán khi khởi tạo Redis thành công (kết hợp cùng các nil-guard tại `redis_adapter.go` và `auth_middleware.go`).
2. **gRPC Server không có xác thực & bật Reflection ở mọi môi trường:**
   * `grpc.NewServer()` chưa có xác thực nội bộ; `reflection.Register(grpcServer)` bật cả ở Production.
   * **Giải pháp:**
     - Chỉ gọi `reflection.Register(grpcServer)` khi `cfg.IsDevelopment()`.
     - Bổ sung cấu hình `GRPC_SHARED_SECRET` & `GRPC_BIND_ADDR` (Go) và `CryptoEngine:GrpcSharedSecret` (.NET).
     - Tạo `NewSharedSecretUnaryInterceptor(secret string)` dùng `crypto/subtle.ConstantTimeCompare` kiểm tra header metadata `x-internal-auth` trên mọi gRPC call; trả `codes.Unauthenticated` khi thiếu hoặc sai; fail-fast nếu môi trường non-development thiếu `GRPC_SHARED_SECRET`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Go Config | `[MODIFY]` | `src/crypto-engine/internal/config/config.go`, `.env.example`, `.env` | Thêm `GRPCSharedSecret`, `GRPCBindAddr` |
| Go gRPC Auth Interceptor | `[NEW]` | `src/crypto-engine/internal/adapters/inbound/grpc/auth_interceptor.go` | Unary interceptor xác thực `x-internal-auth` dùng constant-time compare, trả `codes.Unauthenticated` khi sai/thiếu |
| Go Server Bootstrap | `[MODIFY]` | `src/crypto-engine/cmd/server/main.go` | Dùng `var authCache ports.AuthCachePort`, bind theo `net.JoinHostPort(cfg.GRPCBindAddr, ...)`, gắn `grpc.UnaryInterceptor(...)`, chỉ bật `reflection.Register` khi `cfg.IsDevelopment()`, fail-fast nếu production thiếu `GRPC_SHARED_SECRET` |
| .NET gRPC Client | `[MODIFY]` | `src/management/src/QuickSign.Infrastructure/Cryptography/CryptoEngineGrpcService.cs`, `appsettings.Development.json` | Đọc `CryptoEngine:GrpcSharedSecret` và đính kèm `Metadata` header `x-internal-auth` cho mọi lời gọi gRPC |
| Unit Tests | `[NEW]` / `[MODIFY]` | `src/crypto-engine/tests/unit/grpc_auth_interceptor_test.go`, `src/crypto-engine/tests/unit/verification_service_test.go`, `src/management/test/QuickSign.Infrastructure.Tests/CryptoEngineGrpcServiceTests.cs` | Test nil `authCachePort`, `(*RedisAuthCacheAdapter)(nil)`, và chặn/cho phép gRPC theo secret ở cả Go & .NET |

---

## 4. Error Codes Impact
* Không phát sinh mã lỗi HTTP mới.
* Tầng gRPC sử dụng chuẩn `codes.Unauthenticated` (gRPC status code 16) khi thiếu hoặc sai `x-internal-auth`.

---

## 5. Performance & Background Offloading
* `subtle.ConstantTimeCompare` tốn $O(N)$ nano-giây trên chuỗi secret ngắn, không ảnh hưởng độ trễ gRPC.
* Khi Redis gián đoạn, hệ thống chuyển sang fallback đọc DB trực tiếp mà không panic goroutine.

---

## 6. Execution Checklist
- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Go Nil Safety):** Sửa `main.go` dùng interface `ports.AuthCachePort`.
- [x] **Bước 2 (Go gRPC Security):** Thêm `GRPCSharedSecret`/`GRPCBindAddr` vào `config.go`, `.env.example`, `.env`, tạo `auth_interceptor.go`, gắn vào `main.go` và giới hạn `reflection.Register` cho `DevMode`.
- [x] **Bước 3 (.NET gRPC Client):** Cập nhật `CryptoEngineGrpcService.cs` gửi metadata `x-internal-auth` khi có `CryptoEngine:GrpcSharedSecret` và cấu hình `appsettings.Development.json`.
- [x] **Bước 4 (Testing):** Viết unit tests cho Go (`go vet ./...`, `go build ./cmd/server`, `go test`) và .NET (`dotnet build -c Release`, `dotnet test` **77/77 PASS**).
- [x] **Bước 5 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | gRPC client gửi đúng `x-internal-auth` gọi `GenerateCertificateKeyPair` / `DeleteCertificateKeyPair` | Thành công, xử lý đúng nghiệp vụ |
| **Edge / Boundary** | `VerificationService` chạy với `authCachePort == nil` hoặc `(*RedisAuthCacheAdapter)(nil)` | Không panic; fallback sang PostgreSQL, trả kết quả hợp lệ |
| **Security / Failure** | Client gọi gRPC không có hoặc sai `x-internal-auth` | Bị từ chối ngay với `codes.Unauthenticated`, không chạm tới Vault hay S3 |
| **Security / Failure** | Chạy Go ở `APP_ENV=production` không cấu hình `GRPC_SHARED_SECRET` | Fail-fast lúc khởi động; gRPC reflection bị tắt hoàn toàn |
