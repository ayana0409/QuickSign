# QuickSign — Hệ Thống Ký Số & Xác Thực Tài Liệu Nội Bộ

> [!IMPORTANT]
> **Phạm vi sử dụng (Internal Use Only):**
> **QuickSign** được thiết kế và xây dựng để phục vụ **nhu cầu sử dụng nội bộ** trong tổ chức/môi trường khép kín (và nghiên cứu kiến trúc hệ thống), **không phải sản phẩm thương mại hay dịch vụ Public CA cho môi trường Production đại trà**.
> Hệ thống sử dụng chứng thư số tự ký nội bộ (Self-Signed X.509) quản lý qua HashiCorp Vault nên giá trị tin cậy và xác thực chỉ áp dụng trong phạm vi nội bộ của đơn vị vận hành.

---

## 1. Mục Đích Thiết Kế (Design Goals)

QuickSign giải quyết bài toán **ký số tài liệu PDF / dữ liệu điện tử (JSON)** và **kiểm tra tính toàn vẹn** cho các ứng dụng nội bộ với các nguyên tắc thiết kế cốt lõi sau:

1. **Tách biệt Control Plane (.NET) và Crypto/Data Plane (Go):**
   - **Management Service (.NET 10):** Đảm nhiệm nghiệp vụ quản lý tài khoản, chứng thư số, API Key, lịch sử văn bản, thống kê hệ thống và dọn dẹp lưu trữ.
   - **Crypto Engine (Go):** Đảm nhiệm các tác vụ mật mã và I/O hiệu năng cao (ký PDF chuẩn PAdES-BES, ký JWS RS256/ES256, băm SHA-256, sinh khóa RSA-2048/ECDSA-P256, giao tiếp trực tiếp với Vault, Redis và S3).
2. **Không bao giờ lộ Private Key (Zero Private Key Exposure):**
   - Khóa bí mật được sinh trực tiếp tại Go Crypto Engine và lưu trong **HashiCorp Vault**.
   - Private key chỉ được nạp vào bộ nhớ khi thực hiện ký và được xóa trắng ngay lập tức (`memguard.ZeroBytes` / `ZeroPrivateKey`). Management Service (.NET) và Web Portal không bao giờ tiếp xúc với Private Key.
3. **Chống ảo giác bảo mật (Security Illusion Prevention — [ADR 0001](docs/adr/0001-cryptography-and-distributed-integrity.md)):**
   - Việc quét mã QR trên tài liệu chỉ xác nhận mã văn bản tồn tại và kiểm tra trạng thái chứng thư (`CODE_EXISTS_UNVERIFIED_CONTENT`), **không** khẳng định nội dung file chưa bị sửa. Người kiểm tra bắt buộc phải tải lên tệp gốc để đối chiếu hàm băm mật mã.
4. **Xác thực dài hạn (LTV — Long-Term Validation):**
   - Tính hợp lệ của văn bản được đánh giá tại **thời điểm ký**. Nếu một chứng thư bị thu hồi với mốc `InvalidatedFrom`, chỉ các tài liệu ký sau mốc đó mới bị vô hiệu hóa; tài liệu ký hợp lệ trước đó vẫn giữ nguyên giá trị xác thực.
5. **Giao dịch bù trừ phân tán (Compensating Transactions):**
   - Nếu sinh khóa trong Vault thành công nhưng lưu metadata vào PostgreSQL thất bại, `.NET` gọi gRPC thu hồi khóa vừa tạo trong Vault.
   - Nếu Go ký PDF xong nhưng upload S3 hoặc cập nhật `storage_path` thất bại, worker pool tự động retry và xóa object S3 mồ côi nếu cần.

---

## 2. Kiến Trúc Tổng Thể & Thành Phần

```mermaid
flowchart LR
    User["Người dùng / Hệ thống nội bộ"] --> Web["Next.js Web Portal<br/>(:3000)"]
    User -- "Bearer JWT / X-API-Key" --> GoHTTP["Go Crypto Engine HTTP<br/>(:50052)"]
    Web -- "BFF Auth Cookies" --> Mgmt[".NET Management API<br/>(:5001)"]
    Web -- "Sign / Verify / Download" --> GoHTTP
    Mgmt -- "gRPC + x-internal-auth" --> GoGRPC["Go Crypto Engine gRPC<br/>(:50051)"]

    Mgmt --> PG[("PostgreSQL")]
    Mgmt --> Redis[("Redis Cache")]
    Mgmt -. "JWKS" .-> SSO["SSO Identity (OIDC)"]

    GoHTTP --> PG
    GoHTTP --> Redis
    GoHTTP --> Vault["HashiCorp Vault"]
    GoHTTP --> S3["S3 Storage (Garage/MinIO)"]
    GoHTTP -. "JWKS" .-> SSO
    GoGRPC --> Vault
    GoGRPC --> S3
```

### Cấu trúc thư mục chính

| Thành phần | Đường dẫn | Cổng mặc định | Vai trò chính |
| :--- | :--- | :---: | :--- |
| **Web Portal** | [`src/web/`](src/web) | `3000` | Giao diện người dùng (Next.js 15 App Router, React 19, Tailwind CSS, Zustand), BFF xử lý HttpOnly cookies (`/api/auth/*`). |
| **Management Service** | [`src/management/`](src/management) | `5001` | ASP.NET Core Web API (.NET 10, Clean Architecture, EF Core, FluentValidation, Polly gRPC client). |
| **Crypto Engine** | [`src/crypto-engine/`](src/crypto-engine) | `50052` (HTTP)<br/>`50051` (gRPC) | Dịch vụ mật mã Go (PAdES-BES PDF, RFC 7515 JWS, X.509 self-signed, Vault, Redis, S3 worker pool). |
| **Tài liệu kỹ thuật** | [`docs/`](docs) | — | Đặc tả hệ thống, kiến trúc, API, mã lỗi, ADR và lịch sử các plan triển khai. |

---

## 3. Các Luồng Nghiệp Vụ Chính (Core Flows)

### 3.1. Luồng Đăng Nhập & Quản Lý Phiên (OIDC + BFF HttpOnly Cookies)

1. Người dùng đăng nhập qua Next.js (`/login`) $\rightarrow$ BFF Route `POST /api/auth/login` chuyển tiếp tới `.NET /api/v1/auth/login`.
2. Sau khi xác thực qua SSO Identity, Next.js lưu `qs_refresh_token` và `qs_access_session` vào **HttpOnly cookies** (tự động chia chunk nếu token lớn và bật cờ `Secure` khi chạy sau reverse proxy có `x-forwarded-proto: https`).
3. Khi client gọi `.NET` (`:5001`) hoặc `Go` (`:50052`), cả hai backend đều tự động xác thực chữ ký JWT dựa trên **JWKS** từ SSO Identity.

---

### 3.2. Luồng Cấp Phát Chứng Thư Số (Certificate Issuance)

```mermaid
sequenceDiagram
    actor User
    participant DotNet as ".NET Management (:5001)"
    participant Go as "Go gRPC (:50051)"
    participant Vault as "HashiCorp Vault"
    participant DB as "PostgreSQL"

    User->>DotNet: POST /api/v1/certificates (Subject, Algorithm)
    DotNet->>DotNet: Kiểm tra quota & cấu hình SigningAppearance
    DotNet->>Go: gRPC GenerateCertificateKeyPair (x-internal-auth)
    Go->>Go: Sinh cặp khóa RSA-2048/ECDSA-P256 & X.509 Self-Signed
    Go->>Vault: Lưu Private Key
    Go-->>DotNet: PublicKeyPEM, SerialNumber, VaultKeyPath
    DotNet->>DB: Lưu Certificate metadata
    alt Lưu DB thất bại
        DotNet->>Go: gRPC DeleteCertificateKeyPair (Compensating Rollback)
        Go->>Vault: Xóa Private Key mồ côi
    end
```

---

### 3.3. Luồng Ký Số Tài Liệu PDF (PAdES-BES) & JSON (JWS)

- **Xác thực:** Hỗ trợ `Authorization: Bearer <JWT>` (từ Web Portal) hoặc `X-API-Key` có scope `sign` (cho hệ thống nội bộ khác tích hợp, tra cứu nhanh qua Redis cache với fallback PostgreSQL).
- **Ký PDF (`POST /api/v1/sign/pdf`, giới hạn $\le 25\text{MB}$):**
  1. Go kiểm tra định dạng `%PDF-` trong 1024 byte đầu và nạp chứng thư hợp lệ của user.
  2. Lấy Private Key từ Vault vào RAM (xóa trắng bằng `memguard` sau khi ký).
  3. Sinh mã văn bản duy nhất `DOC-YYYY-XXXXXXXX`, đóng dấu hiển thị QR code (theo `SigningAppearance` cấu hình) và nhúng chữ ký PAdES-BES + `documentCode` vào PKCS#9 Signed Attributes.
  4. Lưu bản ghi văn bản vào PostgreSQL, sau đó đẩy file PDF đã ký vào hàng đợi worker bất đồng bộ để upload lên S3 (không làm chậm response trả file cho người dùng).
  5. Trả về file PDF đã ký kèm header `X-Document-Code`.
- **Ký JSON (`POST /api/v1/sign/json`, giới hạn $\le 5\text{MB}$):**
  - Ký payload JSON theo chuẩn JWS Compact Serialization (RS256 hoặc ES256), gắn `jti = documentCode` vào JWT header và lưu lịch sử vào PostgreSQL.

---

### 3.4. Luồng Xác Thực Toàn Vẹn & Tra Cứu Mã QR

- **Xác thực file / chuỗi JWS (`POST /api/v1/verify/file`, giới hạn $\le 25\text{MB}$):**
  - Bóc tách chữ ký PAdES/JWS, tính lại SHA-256 và đối chiếu với `SignedHash` đã lưu.
  - Kiểm tra trạng thái chứng thư LTV tại thời điểm ký (`VALID`, `TAMPERED_CONTENT`, `CERT_REVOKED`, `CERT_EXPIRED_AT_SIGNING`, `UNTRUSTED_UNKNOWN`).
  - Ghi nhận lượt kiểm tra vào `VerificationLogs` và cập nhật bộ đếm thống kê trên `SignedDocuments`.
- **Tra cứu nhanh mã QR (`GET /api/v1/verify/code/{documentCode}`):**
  - Nếu chứng thư không hợp lệ tại thời điểm ký $\rightarrow$ trả `isValid: false` kèm lý do (`CERT_REVOKED` / `CERT_EXPIRED_AT_SIGNING`).
  - Nếu chứng thư hợp lệ $\rightarrow$ trả mã trạng thái `CODE_EXISTS_UNVERIFIED_CONTENT`, hướng dẫn người dùng upload file gốc để xác thực nội dung.

---

## 4. Hạ Tầng Phụ Thuộc & Chạy Cục Bộ (Local Development)

### Hạ tầng cần có
- **PostgreSQL** (lưu trữ chung schema quản lý và tài liệu)
- **Redis** (cache API Key, chứng thư, và rate-limit/lookup)
- **HashiCorp Vault** (KV engine lưu Private Key tại `VAULT_KV_MOUNT` / `VAULT_PATH_PREFIX`)
- **S3-Compatible Storage** (Garage / MinIO lưu trữ file PDF đã ký)
- **SSO Identity Provider** hỗ trợ OIDC/JWKS

### Khởi chạy từng dịch vụ

1. **Go Crypto Engine (`src/crypto-engine`):**
   - Tạo `.env` từ [`src/crypto-engine/.env.example`](src/crypto-engine/.env.example) và điền thông số Vault, PostgreSQL, Redis, S3, `SSO_AUTHORITY`, `GRPC_SHARED_SECRET`.
   ```bash
   cd src/crypto-engine
   go run ./cmd/server
   ```

2. **.NET Management Service (`src/management`):**
   - Cấu hình `ConnectionStrings`, `CryptoEngine:GrpcEndpoint`, `CryptoEngine:GrpcSharedSecret`, `SsoIdentity` trong `appsettings.Development.json` hoặc User Secrets / biến môi trường.
   ```bash
   cd src/management
   dotnet run --project src/QuickSign.HttpApi.Host
   ```

3. **Next.js Web Portal (`src/web`):**
   - Cấu hình `.env.local` trỏ tới URL của `.NET Management` (`:5001`) và `Go Crypto Engine` (`:50052`).
   ```bash
   cd src/web
   npm install
   npm run dev
   ```
   Truy cập Web Portal tại `http://localhost:3000`.

---

## 5. Kiểm Thử (Testing)

- **Go Crypto Engine:**
  ```bash
  cd src/crypto-engine
  go vet ./...
  go test ./...
  ```
- **.NET Management Service:**
  ```bash
  cd src/management
  dotnet build QuickSign.sln -c Release
  dotnet test QuickSign.sln -c Release
  ```
- **Next.js Web Portal:**
  ```bash
  cd src/web
  npm run lint
  npm run typecheck
  npm run test
  npm run build
  ```

---

## 6. Tài Liệu Chi Tiết (`docs/`)

- [Đặc tả hệ thống (System Specification)](docs/quicksign_system_specification.md)
- [Kiến trúc phần mềm (Software Architecture)](docs/quicksign_software_architecture.md)
- [Đặc tả API (API Specification)](docs/quicksign_api_specification.md)
- [Danh mục mã lỗi (Error Codes)](docs/error_codes.md)
- [ADR 0001 — Cryptography & Distributed Integrity](docs/adr/0001-cryptography-and-distributed-integrity.md)
