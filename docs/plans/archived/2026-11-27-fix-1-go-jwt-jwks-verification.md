# KẾ HOẠCH TRIỂN KHAI (IMPLEMENTATION PLAN)
## KHẮC PHỤC LỖ HỔNG XÁC THỰC JWT (`ParseUnverified`) BẰNG JWKS TẠI GO CRYPTO ENGINE

---

## 1. Metadata
* **Mã Kế Hoạch (Related Issue ID):** `PLAN-2026-11-27-FIX-1-GO-JWT-JWKS`
* **File Kế Hoạch:** `docs/plans/active/2026-11-27-fix-1-go-jwt-jwks-verification.md`
* **Trạng Thái (Status):** `COMPLETED` *(Đã triển khai & kiểm chứng 48/48 tests PASS — 0 ParseUnverified)*
* **Mức Độ Ưu Tiên:** `CRITICAL` (Bảo mật lõi)
* **Phạm Vi Tác Động (Affected Layers):**
  - `src/crypto-engine/` — Bổ sung `ports.JwtVerifierPort` (Hexagonal Port), triển khai `sso_jwks.JwksJwtVerifier` (Outbound Adapter) xác thực chữ ký RSA/ECDSA qua OIDC Discovery + JWKS caching + chống spam `kid`, loại bỏ hoàn toàn `ParseUnverified` tại `AuthMiddleware` (`RequireAuth` và `OptionalAuth`), wiring tại `cmd/server/main.go`, cập nhật cấu hình `SSO_INSECURE_SKIP_VERIFY` tùy chọn cho môi trường local self-signed, và bổ sung bộ unit tests bảo mật đầy đủ.
  - `docs/` — Kiểm tra đồng bộ `docs/error_codes.md` (không phát sinh mã lỗi mới; tái sử dụng chuẩn `UNAUTHORIZED`, `SESSION_EXPIRED`, `SERVICE_UNAVAILABLE`).

---

## 2. Phân Tích Vấn Đề & Thiết Kế Giải Pháp

### 2.1. Hiện Trạng Lỗ Hổng
* Tại `src/crypto-engine/internal/adapters/inbound/http/auth_middleware.go`, cả `RequireAuth` lẫn `OptionalAuth` đều đang dùng `parser.ParseUnverified(tokenStr, claims)` và chỉ kiểm tra `exp` (thậm chí `OptionalAuth` bỏ qua luôn `exp`) + `sub`.
* Trường `ssoAuthority` đã được truyền vào `NewAuthMiddleware` nhưng không được sử dụng.
* Kẻ tấn công có thể tự tạo một JWT bất kỳ (`alg: none` hoặc ký bằng khóa giả) với `sub` của nạn nhân để gọi trực tiếp cổng HTTP của Go Crypto Engine (`POST /api/v1/sign/pdf`, `POST /api/v1/sign/json`, `GET /api/v1/documents/{id}/download`).

### 2.2. Nguyên Tắc Thiết Kế (Hexagonal + Fail-Closed + Đồng Bộ `.NET`)
1. **Tuân thủ Kiến trúc Hexagonal (`AGENT.md` §1.2):**
   * Định nghĩa Outbound Port `JwtVerifierPort` trong `internal/core/ports/outbound.go` nhận `tokenStr` và trả về `*domain.JwtUserClaims` (`Subject`, `Roles`).
   * Triển khai Outbound Adapter `JwksJwtVerifier` tại `internal/adapters/outbound/sso_jwks/jwks_verifier.go` — không dùng thêm thư viện ngoài (chỉ dùng Go stdlib `crypto/rsa`, `crypto/ecdsa`, `crypto/elliptic`, `encoding/base64`, `math/big`, `net/http` kết hợp `github.com/golang-jwt/jwt/v5` đã có sẵn trong `go.mod`).
2. **OIDC Discovery & JWKS Caching An Toàn:**
   * Chuẩn hóa `authority = strings.TrimRight(ssoAuthority, "/")`.
   * Gọi `{authority}/.well-known/openid-configuration` (HTTP timeout `5s`) lấy `jwks_uri` (fallback `{authority}/.well-known/jwks`).
   * Parse các khóa công khai có `use == "sig"` (hoặc rỗng): hỗ trợ `kty = "RSA"` (`n`, `e`) và `kty = "EC"` (`crv` = `P-256`/`P-384`/`P-521`, `x`, `y`).
   * Cache bộ khóa trong RAM theo `kid` với `TTL = 1 giờ` bằng `sync.RWMutex`.
   * **Key Rotation & Chống DoS spam `kid`:** Khi gặp `kid` chưa có trong cache, chỉ kích hoạt tải lại JWKS nếu đã qua khoảng nghỉ tối thiểu **30 giây** (`minRefreshInterval`) và gộp các request đồng thời (chống thundering herd).
3. **Xác Thực Chữ Ký & Claims Khớp 100% Với `.NET`:**
   * **Whitelist thuật toán ký (`jwt.WithValidMethods`):** Chỉ cho phép `RS256`, `RS384`, `RS512`, `ES256`, `ES384`, `ES512`. **Từ chối tuyệt đối** `none`, `HS256`, `HS384`, `HS512` (chống tấn công algorithm confusion).
   * **Kiểm tra Issuer (`iss`):** Phải khớp chính xác `authority` hoặc `authority + "/"` (khớp cấu hình `ValidIssuers` trên `.NET`).
   * **Kiểm tra thời hạn (`exp`, `nbf`) + Clock Skew:** Bắt buộc có `exp` (`jwt.WithExpirationRequired()`), cho phép lệch đồng hồ `5 phút` (`jwt.WithLeeway(5 * time.Minute)`, khớp `ClockSkew` trên `.NET`).
   * **Flexible Role Parsing (`AGENT.md` §5.2):** Hỗ trợ đọc claim `role` dạng chuỗi đơn hoặc mảng chuỗi trong `JwtUserClaims` nếu cần về sau.
4. **Chính Sách Fail-Closed Tuyệt Đối:**
   * **Cấm tuyệt đối `ParseUnverified`** ở mọi nơi trong production code (cả `RequireAuth` lẫn `OptionalAuth`).
   * Nếu `jwtVerifier == nil` (chưa cấu hình `SSO_AUTHORITY`): `RequireAuth` từ chối Bearer JWT (`401 UNAUTHORIZED`, vẫn cho phép `X-API-Key` hoạt động); `OptionalAuth` bỏ qua Bearer header và tiếp tục như khách ẩn danh (không gắn `UserIDContextKey`).
   * Nếu chưa có cache JWKS và không thể kết nối tới SSO: trả `503 SERVICE_UNAVAILABLE` (fail-closed).

---

## 3. Architecture Impact (Thành Phần Tạo Mới / Thay Đổi)

| Thành Phần | Trạng Thái | File | Mô Tả Thay Đổi |
| :--- | :---: | :--- | :--- |
| Domain Auth Types & Errors | `[NEW]` | `src/crypto-engine/internal/core/domain/auth.go` | Khai báo `JwtUserClaims`, `FlexibleRoleClaim` (unmarshal cả string và `[]string`), cùng sentinel errors `ErrTokenExpired`, `ErrTokenInvalid`, `ErrJwksUnavailable` |
| Outbound Port | `[MODIFY]` | `src/crypto-engine/internal/core/ports/outbound.go` | Bổ sung interface `JwtVerifierPort` với phương thức `VerifyAccessToken(ctx context.Context, tokenStr string) (*domain.JwtUserClaims, error)` |
| Outbound Adapter (JWKS) | `[NEW]` | `src/crypto-engine/internal/adapters/outbound/sso_jwks/jwks_verifier.go` | Triển khai `JwksJwtVerifier`: OIDC discovery, tải & parse RSA/EC JWK, cache RAM TTL 1h, rate-limited refresh 30s khi xoay vòng `kid`, kiểm tra chữ ký `golang-jwt/jwt/v5` với algorithm whitelist + issuer + `exp` + leeway 5m |
| Config | `[MODIFY]` | `src/crypto-engine/internal/config/config.go`, `src/crypto-engine/.env.example` | Bổ sung `SSOInsecureSkipVerify` (mặc định `false`, chỉ bật ở local nếu SSO dùng chứng chỉ self-signed) |
| Inbound Middleware | `[MODIFY]` | `src/crypto-engine/internal/adapters/inbound/http/auth_middleware.go` | Thay `ssoAuthority string` bằng `jwtVerifier ports.JwtVerifierPort`; xóa 100% `ParseUnverified` ở cả `RequireAuth` (map `ErrTokenExpired` $\rightarrow$ `401 SESSION_EXPIRED`, `ErrJwksUnavailable` $\rightarrow$ `503 SERVICE_UNAVAILABLE`, còn lại $\rightarrow$ `401 UNAUTHORIZED`) và `OptionalAuth` |
| Composition Root | `[MODIFY]` | `src/crypto-engine/cmd/server/main.go` | Khởi tạo `sso_jwks.NewJwksJwtVerifier(...)` khi `cfg.SSOAuthority != ""` (kèm warm-up bất đồng bộ không chặn startup) và inject vào `NewAuthMiddleware` |
| Unit Tests | `[NEW]` / `[MODIFY]` | `src/crypto-engine/tests/unit/jwks_verifier_test.go`, `src/crypto-engine/tests/unit/auth_middleware_test.go` | Unit tests dùng `httptest.NewServer` giả lập OIDC Discovery + JWKS endpoint (RSA-2048 & ECDSA-P256, chữ ký giả, `alg: none`, `HS256`, hết hạn `exp`, sai `iss`, xoay vòng `kid`, cooldown chống DoS, SSO lỗi 503, `OptionalAuth` với token giả/hết hạn) |

---

## 4. Error Codes Impact
* Không thêm mã lỗi mới. Sử dụng đúng các mã lỗi chuẩn đã đăng ký trong `docs/error_codes.md`:
  * `UNAUTHORIZED` (`401`): Token sai định dạng, sai chữ ký, sai `iss`, thiếu `sub`, hoặc thuật toán bị cấm (`none`, `HS256`).
  * `SESSION_EXPIRED` (`401`): Chữ ký JWT hợp lệ nhưng đã quá hạn `exp` (sau khi trừ 5 phút leeway).
  * `SERVICE_UNAVAILABLE` (`503`): Không tải được JWKS từ SSO khi cache đang rỗng.

---

## 5. Performance & Background Offloading
* **Xác thực `O(1)` trong RAM:** Sau lần lấy JWKS đầu tiên, mọi request Bearer JWT chỉ thực hiện `RLock` tra cứu `map[kid]crypto.PublicKey` và verify chữ ký tại chỗ (`< 0.5ms`), không phát sinh HTTP call sang SSO.
* **Warm-up nền khi khởi động:** Gọi `WarmUp(ctx)` trong goroutine timeout `5s` ở `main.go` để sẵn sàng bộ khóa ngay khi server mở cổng mà không làm chậm quá trình startup.
* **Chống Thundering Herd & DoS `kid`:** Khóa ghi `refreshMu` kết hợp `minRefreshInterval = 30s` đảm bảo tối đa 1 request refresh JWKS được gửi sang SSO trong mỗi 30 giây dù bị spam hàng nghìn `kid` lạ cùng lúc.

---

## 6. Execution Checklist

- [x] **Bước 0:** Chuyển trạng thái kế hoạch `DRAFT` $\rightarrow$ `APPROVED` $\rightarrow$ `IN_PROGRESS` sau khi được duyệt.
- [x] **Bước 1 (Domain & Port):** Tạo `internal/core/domain/auth.go` (`JwtUserClaims`, `FlexibleRoleClaim`, sentinel errors) và thêm `JwtVerifierPort` vào `internal/core/ports/outbound.go`.
- [x] **Bước 2 (JWKS Outbound Adapter):** Triển khai `internal/adapters/outbound/sso_jwks/jwks_verifier.go` hỗ trợ OIDC discovery, RSA/EC JWK decoding, TTL cache 1h, rate-limited rotation refresh 30s, strict algorithm/issuer/expiry validation.
- [x] **Bước 3 (Middleware & Wiring):** Cập nhật `internal/config/config.go`, `.env.example`, `internal/adapters/inbound/http/auth_middleware.go` (xóa hoàn toàn `ParseUnverified` ở cả `RequireAuth` và `OptionalAuth`), và wiring tại `cmd/server/main.go`.
- [x] **Bước 4 (Automated Testing & Verification):** Viết bộ unit tests tại `tests/unit/jwks_verifier_test.go` và cập nhật `tests/unit/auth_middleware_test.go`; chạy `go vet ./...` và `go test -v -race ./internal/... ./tests/unit/...`.
- [x] **Bước 5 (Handover):** Cập nhật `walkthrough.md`, đánh dấu `COMPLETED` và lưu trữ plan vào `docs/plans/archived/`.

---

## 7. Test Verification Matrix

| Nhóm | Kịch Bản Kiểm Thử | Kết Quả Kỳ Vọng |
| :--- | :--- | :--- |
| **Happy Path** | JWT ký bằng khóa RSA-2048 khớp JWKS, đúng `iss`, còn hạn `exp`, có `sub` | `RequireAuth` và `OptionalAuth` xác thực thành công, gắn đúng `UserIDContextKey` |
| **Happy Path** | JWT ký bằng khóa ECDSA-P256 khớp JWKS | Xác thực thành công |
| **Edge / Boundary** | SSO xoay vòng khóa sang `kid-2` mới chưa có trong cache (đã qua cooldown) | Tự động gọi refresh JWKS 1 lần, nạp `kid-2` và xác thực thành công |
| **Edge / Boundary** | `iss` có dấu `/` cuối (`https://idp/`) vs không có `/` (`https://idp`) | Cả hai đều được chấp nhận đồng bộ với `.NET` |
| **Edge / Boundary** | Token quá `exp` 2 phút (nằm trong leeway 5 phút) vs quá 10 phút | Quá 2 phút: chấp nhận; quá 10 phút: trả `401 SESSION_EXPIRED` |
| **Security / Failure** | JWT giả mạo (đổi `sub` sau khi ký hoặc ký bằng private key khác) | Trả `401 UNAUTHORIZED`, tuyệt đối không đi vào handler |
| **Security / Failure** | JWT dùng `alg: none` hoặc `HS256` (algorithm confusion) | Từ chối ngay `401 UNAUTHORIZED` |
| **Security / Failure** | JWT sai `iss`, thiếu `exp`, hoặc thiếu `sub` | Trả `401 UNAUTHORIZED` |
| **Security / Failure** | Spam liên tục `kid` lạ trong vòng `< 30s` | Chỉ gửi tối đa 1 request refresh tới JWKS server (chống DoS) |
| **Security / Failure** | `OptionalAuth` nhận JWT giả mạo hoặc hết hạn | Không gắn `UserIDContextKey`, request tiếp tục ở chế độ ẩn danh |
| **Security / Failure** | JWKS server mất kết nối khi cache đang rỗng | Trả `503 SERVICE_UNAVAILABLE` (fail-closed) |
