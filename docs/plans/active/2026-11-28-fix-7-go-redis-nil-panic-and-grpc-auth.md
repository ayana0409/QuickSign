# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-7: XỬ LÝ NIL-INTERFACE PANIC KHI REDIS MẤT KẾT NỐI & BẢO MẬT gRPC SERVER (GO CRYPTO ENGINE)

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-28-FIX-7-GO-REDIS-NIL-AND-GRPC-AUTH`
* **File Kế Hoạch:** `docs/plans/active/2026-11-28-fix-7-go-redis-nil-panic-and-grpc-auth.md`
* **Trạng Thái (Status):** `DRAFT` *(Chờ phê duyệt — chưa chỉnh sửa mã nguồn)*
* **Mức Độ Ưu Tiên:** `CRITICAL` (Chống crash dịch vụ và ngăn truy cập trái phép xóa khóa Vault / file S3 qua gRPC)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `cmd/server/main.go`, `internal/config/config.go`, `internal/adapters/outbound/redis/redis_adapter.go`, `internal/adapters/inbound/http/auth_middleware.go`, `internal/adapters/inbound/grpc/` (thêm auth interceptor), `.env.example`, và unit tests.
  - `src/management/` — `src/QuickSign.Infrastructure/Cryptography/CryptoEngineGrpcService.cs` (gửi kèm shared-secret metadata trên mọi lời gọi gRPC tới Go Crypto Engine).

---

## 2. Phân Tích Vấn Đề & Giải Pháp
1. **Typed Nil Interface gây Panic khi Redis chết lúc khởi động:**
   * Tại `main.go`, biến `var redisCache *redis.RedisAuthCacheAdapter` giữ con trỏ `nil` có kiểu cụ thể khi Redis ping thất bại. Khi truyền vào `ports.AuthCachePort`, interface không còn bằng `nil`, khiến `if s.authCachePort != nil` ở `VerificationService` trả `true` và gọi method trên receiver `nil` $\rightarrow$ panic tại `r.client == nil`.
   * Tại `AuthMiddleware` (`RequireAuth` và `OptionalAuth`), code gọi thẳng `m.authCachePort.GetApiKey(...)` và `SetApiKey(...)` mà không kiểm tra `nil`.
   * **Giải pháp:**
     - Khai báo biến kiểu interface `var authCache ports.AuthCachePort` tại `main.go` và chỉ gán khi khởi tạo thành công.
     - Thêm kiểm tra `if m.authCachePort != nil` tại mọi điểm truy cập trong `AuthMiddleware`.
     - Thêm phòng thủ receiver `if r == nil || r.client == nil` ở đầu các method của `RedisAuthCacheAdapter`.
2. **gRPC Server không có xác thực & bật Reflection ở mọi môi trường:**
   * `grpc.NewServer()` chưa có xác thực nội bộ; `reflection.Register(grpcServer)` bật cả ở Production. Bất kỳ tiến trình nào chạm cổng `50051` đều có thể gọi `DeleteCertificateKeyPair`, `DeleteSignedDocuments`, hoặc `GenerateCertificateKeyPair`.
   * **Giải pháp:**
     - Chỉ gọi `reflection.Register(grpcServer)` khi `cfg.IsDevelopment()`.
     - Bổ sung cấu hình `GRPC_SHARED_SECRET` (Go) và `CryptoEngine:GrpcSharedSecret` (.NET).
     - Tạo `NewSharedSecretUnaryInterceptor(secret string)` dùng `crypto/subtle.ConstantTimeCompare` kiểm tra header metadata `x-internal-auth` trên mọi gRPC call (trừ khi chạy local dev chưa cấu hình secret sẽ ghi `[WARN]`; ở môi trường non-development bắt buộc phải có `GRPC_SHARED_SECRET`, nếu trống sẽ fail-fast lúc khởi động).
     - Hỗ trợ `GRPC_BIND_ADDR` (mặc định rỗng/tùy chọn theo môi trường triển khai) trong `config.go`.

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Go Config | `[MODIFY]` | `src/crypto-engine/internal/config/config.go`, `.env.example` | Thêm `GRPCSharedSecret`, `GRPCBindAddr` |
| Go gRPC Auth Interceptor | `[NEW]` | `src/crypto-engine/internal/adapters/inbound/grpc/auth_interceptor.go` | Unary interceptor xác thực `x-internal-auth` dùng constant-time compare, trả `codes.Unauthenticated` khi sai/thiếu |
| Go Server Bootstrap | `[MODIFY]` | `src/crypto-engine/cmd/server/main.go` | Dùng `var authCache ports.AuthCachePort`, gắn `grpc.UnaryInterceptor(...)`, chỉ bật `reflection.Register` khi `cfg.IsDevelopment()`, fail-fast nếu production thiếu `GRPC_SHARED_SECRET` |
| Go Redis Adapter | `[MODIFY]` | `src/crypto-engine/internal/adapters/outbound/redis/redis_adapter.go` | Thêm guard `if r == nil \|\| r.client == nil` trong `GetApiKey`, `SetApiKey`, `CheckAndRecordVerifyRateLimit` |
| Go Auth Middleware | `[MODIFY]` | `src/crypto-engine/internal/adapters/inbound/http/auth_middleware.go` | Kiểm tra `m.authCachePort != nil` trong cả `RequireAuth` và `OptionalAuth` |
| .NET gRPC Client | `[MODIFY]` | `src/management/src/QuickSign.Infrastructure/Cryptography/CryptoEngineGrpcService.cs` | Đọc `CryptoEngine:GrpcSharedSecret` và đính kèm `Metadata` header `x-internal-auth` cho mọi lời gọi gRPC |
| Unit Tests | `[NEW]` / `[MODIFY]` | `src/crypto-engine/tests/unit/auth_middleware_test.go`, `grpc_auth_interceptor_test.go`, `verification_service_test.go`, `src/management/test/QuickSign.Infrastructure.Tests/CryptoEngineGrpcServiceTests.cs` | Test nil `authCachePort`, nil `*RedisAuthCacheAdapter`, và chặn/cho phép gRPC theo secret |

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
- [ ] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [ ] **Bước 1 (Go Nil Safety):** Sửa `main.go` dùng interface `ports.AuthCachePort`, thêm nil guard trong `auth_middleware.go` và `redis_adapter.go`.
- [ ] **Bước 2 (Go gRPC Security):** Thêm `GRPCSharedSecret`/`GRPCBindAddr` vào `config.go` & `.env.example`, tạo `auth_interceptor.go`, gắn vào `main.go` và giới hạn `reflection.Register` cho `DevMode`.
- [ ] **Bước 3 (.NET gRPC Client):** Cập nhật `CryptoEngineGrpcService.cs` gửi metadata `x-internal-auth` khi có `CryptoEngine:GrpcSharedSecret`.
- [ ] **Bước 4 (Testing):** Viết unit tests cho Go (`go vet ./...`, `go test -v -race ./...`) và .NET (`dotnet build --configuration Release`, `dotnet test`).
- [ ] **Bước 5 (Handover):** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | gRPC client gửi đúng `x-internal-auth` gọi `GenerateCertificateKeyPair` / `DeleteCertificateKeyPair` | Thành công, xử lý đúng nghiệp vụ |
| **Edge / Boundary** | Go khởi động khi Redis không kết nối được (`authCachePort == nil`), client gửi request dùng `X-API-Key` tới `RequireAuth` & `OptionalAuth` và gọi `VerifyFile` / `VerifyByCode` | Không panic; fallback sang PostgreSQL, trả về kết quả hợp lệ |
| **Edge / Boundary** | Gọi method trực tiếp trên `(*RedisAuthCacheAdapter)(nil)` | Trả về giá trị fallback an toàn, không panic |
| **Security / Failure** | Client gọi gRPC không có hoặc sai `x-internal-auth` | Bị từ chối ngay với `codes.Unauthenticated`, không chạm tới Vault hay S3 |
| **Security / Failure** | Chạy Go ở `APP_ENV=production` không cấu hình `GRPC_SHARED_SECRET` | Fail-fast lúc khởi động; gRPC reflection bị tắt hoàn toàn |
