# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## FIX-13: BẢO MẬT BỔ SUNG, CHỐNG RACE CONDITION SHUTDOWN, GỠ CVE AUTOMAPPER & VỆ SINH BUILD/LINT TOÀN HỆ THỐNG

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-29-FIX-13-RESIDUAL-HARDENING-AND-HYGIENE`
* **File Kế Hoạch:** `docs/plans/active/2026-11-29-fix-13-residual-hardening-and-hygiene.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã triển khai và kiểm thử thành công)*
* **Mức Độ Ưu Tiên:** `MEDIUM` (Bịt kín các edge case DoS/shutdown/CORS, xử lý 3 cảnh báo CVE High `NU1903` và khôi phục `npm run lint`)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — `internal/adapters/inbound/http/sign_handler.go`, `verify_handler.go`, `router.go`, `http_helpers.go`, `internal/core/services/signing_service.go`, `internal/config/config.go`, `cmd/server/main.go`, `.env.example`, và unit tests.
  - `src/management/` — `QuickSign.HttpApi.Host/Configuration/HostConfigurationExtensions.cs`, `QuickSign.Infrastructure/Cryptography/CryptoEngineGrpcService.cs`, `QuickSign.Application/QuickSign.Application.csproj`, `QuickSign.Application/DependencyInjection.cs`, `QuickSign.Application/Mappings/`, các AppService dùng mapper, `QuickSign.EntityFrameworkCore.csproj` / `QuickSign.Application.Tests.csproj`, và unit tests.
  - `src/web/` — Thêm `eslint.config.mjs` cho ESLint v9.

---

## 2. Phân Tích Vấn Đề & Giải Pháp

### A. Go Crypto Engine (`src/crypto-engine`)
1. **Thiếu `http.MaxBytesReader` ở `POST /api/v1/sign/json` & kiểm tra chính xác ngưỡng 25 MB cho file upload:**
   * `HandleSignJson` đọc thẳng `r.Body` không giới hạn kích thước (nguy cơ OOM DoS).
   * `HandleSignPdf` & `HandleVerifyFile` bọc `MaxUploadRequestBytes` (`26 MB`) nhưng chưa kiểm tra `int64(len(fileBytes)) > MaxPdfUploadBytes` (`25 MB`) sau `io.ReadAll(file)` và chưa có `defer r.MultipartForm.RemoveAll()` để dọn tệp tạm nếu multipart tràn ra đĩa.
   * **Giải pháp:**
     - Thêm hằng số `MaxJsonSignRequestBytes int64 = 5 << 20` (5 MB) trong `http_helpers.go`, bọc `r.Body = http.MaxBytesReader(w, r.Body, MaxJsonSignRequestBytes)` trong `HandleSignJson` và trả `413 INVALID_PAYLOAD` khi vượt ngưỡng.
     - Tại `HandleSignPdf` và `HandleVerifyFile`, thêm `defer func() { if r.MultipartForm != nil { _ = r.MultipartForm.RemoveAll() } }()` và kiểm tra tường minh `if int64(len(fileBytes)) > MaxPdfUploadBytes` trả `413 INVALID_PAYLOAD`.
2. **Nguy cơ `panic: send on closed channel` tại `SigningService.Close()`:**
   * Nếu `httpServer.Shutdown(10s)` hết timeout trong khi request `/sign/pdf` vẫn đang chạy tới bước đẩy task vào `s.uploadQueue`, lệnh `close(s.uploadQueue)` trong `SigningService.Close()` sẽ gây panic.
   * **Giải pháp:** Bổ sung `uploadMu sync.RWMutex` và cờ `uploadClosed bool` (tương tự cơ chế đã làm ở `AuthMiddleware`), tách helper `enqueueUploadTask(...)` kiểm tra `uploadClosed` trước khi gửi vào channel.
3. **CORS Wildcard `*` ở Production (`router.go`) & log địa chỉ gRPC (`main.go`):**
   * `router.go` hardcode `Access-Control-Allow-Origin: *` ở mọi môi trường.
   * `main.go` in `listening on :%d` thay vì `grpcListenAddr`.
   * **Giải pháp:**
     - Thêm `CORS_ALLOWED_ORIGINS` (CSV) trong `config.go` & `.env.example`, truyền `AllowedOrigins []string` vào `RouterConfig`. Khi `DevMode == true` và `AllowedOrigins` rỗng, cho phép `*` tiện phát triển local; khi cấu hình tường minh hoặc ở Production, chỉ phản hồi `Access-Control-Allow-Origin: <origin>` khớp danh sách kèm `Vary: Origin`.
     - Sửa log khởi động gRPC tại `main.go` in đúng `grpcListenAddr`.

### B. .NET Management Service (`src/management`)
4. **Defense-in-depth cho policy `AdminOnly` & fail-fast `GrpcSharedSecret` ở Production:**
   * `AdminOnly` trong `HostConfigurationExtensions.cs` chưa gọi `.RequireAuthenticatedUser()`.
   * `CryptoEngineGrpcService` không fail-fast ở Production nếu thiếu `CryptoEngine:GrpcSharedSecret` (dẫn tới lỗi `503` lúc runtime thay vì báo lỗi ngay lúc khởi động).
   * **Giải pháp:**
     - Thêm `.RequireAuthenticatedUser()` vào policy `AuthorizationPolicies.AdminOnly`.
     - Truyền `IHostEnvironment` (hoặc kiểm tra qua `IHostEnvironment` inject vào `CryptoEngineGrpcService`): ở môi trường non-development (`!environment.IsDevelopment()`), nếu `CryptoEngine:GrpcSharedSecret` rỗng sẽ ném `InvalidOperationException` fail-fast (đồng bộ với Go).
5. **Xử lý 3 cảnh báo CVE High `NU1903` trên `AutoMapper 13.0.1` & xung đột phiên bản EF Core `MSB3277`:**
   * Dự án từng hạ `AutoMapper` về `13.0.1` (bản MIT cuối cùng) để tránh license thương mại từ bản 14+, nhưng `13.0.1` hiện bị NuGet cảnh báo 3 CVE High (`GHSA-6vhm-j9h7-f9gh`, `GHSA-gpwp-5797-mjff`, `GHSA-rvv3-g6hj-g44x`). Toàn bộ codebase hiện chỉ map các cặp Entity $\leftrightarrow$ DTO đơn giản (không dùng `.ProjectTo`).
   * Đồng thời `QuickSign.Application.Tests` có warning `MSB3277` do lệch version `Microsoft.EntityFrameworkCore` (`10.0.4` vs `10.0.15`).
   * **Giải pháp:**
     - Thay thế hoàn toàn `AutoMapper` bằng bộ **static mapping extension methods thuần C#** trong `QuickSign.Application/Mappings/QuickSignMappings.cs` (type-safe tại compile-time, không reflection, không license thương mại, xóa sạch 100% cảnh báo `NU1903`).
     - Gỡ package `AutoMapper` khỏi `QuickSign.Application.csproj`, gỡ `AddAutoMapper` trong `DependencyInjection.cs` và xóa `QuickSignApplicationAutoMapperProfile.cs`.
     - Đồng bộ version `Microsoft.EntityFrameworkCore` lên `10.0.15` thống nhất trên toàn solution để `dotnet build --configuration Release` đạt **0 Warning, 0 Error**.

### C. Next.js Web (`src/web`)
6. **Khôi phục `npm run lint` cho ESLint v9:**
   * `package.json` đang dùng `eslint ^9.20.0` và `eslint-config-next ^15.1.6` nhưng thiếu `eslint.config.mjs`.
   * **Giải pháp:** Tạo `src/web/eslint.config.mjs` theo chuẩn ESLint Flat Config của Next.js 15 (bỏ qua `.next/`, `node_modules/`), chạy `npm run lint` và xử lý sạch các lỗi lint (nếu có).

---

## 3. Architecture Impact

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Go HTTP & Config | `[MODIFY]` | `src/crypto-engine/internal/config/config.go`, `.env.example`, `internal/adapters/inbound/http/http_helpers.go`, `sign_handler.go`, `verify_handler.go`, `router.go`, `cmd/server/main.go` | Thêm `MaxJsonSignRequestBytes`, check chính xác `> MaxPdfUploadBytes`, `defer MultipartForm.RemoveAll()`, `CORS_ALLOWED_ORIGINS`, sửa log `grpcListenAddr` |
| Go Signing Service | `[MODIFY]` | `src/crypto-engine/internal/core/services/signing_service.go` | Thêm `uploadMu` + `uploadClosed` chống `send on closed channel` khi shutdown timeout |
| .NET Host & gRPC | `[MODIFY]` | `QuickSign.HttpApi.Host/Configuration/HostConfigurationExtensions.cs`, `QuickSign.Infrastructure/Cryptography/CryptoEngineGrpcService.cs` | Thêm `RequireAuthenticatedUser()` cho `AdminOnly`; fail-fast `GrpcSharedSecret` khi `!IsDevelopment()` |
| .NET Mapping Refactor | `[NEW]` / `[MODIFY]` / `[DELETE]` | `QuickSign.Application/Mappings/QuickSignMappings.cs` (`[NEW]`), xóa `QuickSignApplicationAutoMapperProfile.cs`, cập nhật `QuickSign.Application.csproj`, `DependencyInjection.cs`, các AppService & Test liên quan | Thay `AutoMapper 13.0.1` bằng static C# mapper; gỡ bỏ hoàn toàn 3 cảnh báo CVE `NU1903`; đồng bộ phiên bản EF Core `10.0.15` |
| Next.js ESLint | `[NEW]` | `src/web/eslint.config.mjs` | Cấu hình Flat Config ESLint v9 cho Next.js 15 |
| Unit Tests | `[MODIFY]` | `src/crypto-engine/tests/unit/signing_service_test.go`, `http_helpers_test.go`, `src/management/test/...` | Test `HandleSignJson` quá 5 MB, file PDF `25.5 MB`, `SigningService.Close()` concurrency, CORS origins, `CryptoEngineGrpcService` fail-fast ở Production, và chạy lại toàn bộ 93 .NET tests |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Tái sử dụng `INVALID_PAYLOAD` (HTTP `413` khi vượt giới hạn dung lượng JSON/PDF).

---

## 5. Performance & Background Offloading
* Thay `AutoMapper` bằng static mapping thuần C# loại bỏ chi phí reflection lúc khởi động và giảm allocation trên các luồng danh sách (`GetMyDocumentsAsync`, `GetCertificatesAsync`, `GetVerificationHistoryAsync`).
* `defer r.MultipartForm.RemoveAll()` giải phóng ngay file tạm trên đĩa sau khi đọc xong request multipart.

---

## 6. Execution Checklist
- [x] **Bước 0:** Chuyển trạng thái plan `DRAFT` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Go Hardening):** Bọc `MaxBytesReader` cho `HandleSignJson`, check chính xác `MaxPdfUploadBytes` & `defer MultipartForm.RemoveAll()` cho `HandleSignPdf`/`HandleVerifyFile`, thêm `uploadMu`/`uploadClosed` trong `SigningService`, cấu hình `CORS_ALLOWED_ORIGINS` trong `config.go`/`router.go`, sửa log `grpcListenAddr` trong `main.go`.
- [x] **Bước 2 (.NET Auth & Fail-Fast):** Thêm `RequireAuthenticatedUser()` cho policy `AdminOnly`; fail-fast `GrpcSharedSecret` trong `CryptoEngineGrpcService` khi `!IsDevelopment()`.
- [x] **Bước 3 (.NET Remove AutoMapper CVE & EF Core Warning):** Tạo `QuickSignMappings.cs`, thay thế `IMapper` trong các AppService & test, gỡ `AutoMapper` khỏi `QuickSign.Application.csproj`, đồng bộ phiên bản EF Core `10.0.15`.
- [x] **Bước 4 (Next.js ESLint):** Tạo `src/web/eslint.config.mjs` và đảm bảo `npm run lint` pass sạch.
- [x] **Bước 5 (Full Pre-Handover Verification):**
  - Go: `go vet ./...` & `go test ./...`
  - .NET: `dotnet build QuickSign.sln --configuration Release` (**0 Warning, 0 Error**) & `dotnet test QuickSign.sln -c Release`
  - Next.js: `npm run lint`, `npx tsc --noEmit`, `npm run test`, `npm run build`
- [x] **Bước 6 (Handover):** Đánh dấu `COMPLETED` và chuyển plan sang `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | Ký JSON hợp lệ ($\le 5\text{MB}$), ký PDF hợp lệ ($\le 25\text{MB}$), request CORS từ origin được phép | Trả `200 OK`, header `Access-Control-Allow-Origin` khớp origin và có `Vary: Origin` |
| **Edge / Boundary** | Gửi file PDF nặng `25 MB + 1 byte` (dù nhỏ hơn `MaxUploadRequestBytes` 26 MB) tới `/sign/pdf` hoặc `/verify/file` | Bị chặn với `413 INVALID_PAYLOAD` |
| **Edge / Boundary** | Gọi `SigningService.Close()` đồng thời với `SignPdf` | Không xảy ra `panic: send on closed channel` |
| **Security / Failure** | Gửi JSON payload > 5 MB tới `POST /api/v1/sign/json` | Bị cắt ngay bởi `http.MaxBytesReader`, trả `413 INVALID_PAYLOAD` |
| **Security / Failure** | Request CORS từ origin lạ ở chế độ Production | Không gắn header `Access-Control-Allow-Origin` cho origin lạ |
| **Security / Failure** | Khởi tạo `CryptoEngineGrpcService` ở `Production` khi thiếu `CryptoEngine:GrpcSharedSecret` | Ném `InvalidOperationException` fail-fast lúc boot |
| **Build & Lint** | Chạy toàn bộ build/lint/test trên Go, .NET, Next.js | 0 Error, 0 cảnh báo `NU1903`/`MSB3277`, `npm run lint` & toàn bộ unit tests pass 100% |
