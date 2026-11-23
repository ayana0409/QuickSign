import { afterEach, describe, expect, it, vi } from "vitest";
import { tokenMemory } from "@/lib/token-memory";
import { adminService } from "@/services/admin.service";

function createTestJwt(): string {
  const payload = Buffer.from(
    JSON.stringify({
      sub: "admin-1",
      role: "Admin",
      exp: Math.floor(Date.now() / 1000) + 3600,
    })
  ).toString("base64url");
  return `header.${payload}.sig`;
}

describe("adminService", () => {
  afterEach(() => {
    tokenMemory.clear();
    vi.unstubAllGlobals();
  });

  it("calls GET /admin/stats/overview with Bearer token", async () => {
    const token = createTestJwt();
    tokenMemory.setAccessToken(token);

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          totalSignedDocuments: 10,
          totalVerifications: 50,
          uniqueVerifications: 30,
          tamperedAlerts: 1,
          activeCertificates: 4,
          activeApiKeys: 2,
        }),
        { status: 200, headers: { "Content-Type": "application/json" } }
      )
    );
    vi.stubGlobal("fetch", fetchMock);

    const res = await adminService.getSystemOverview();

    expect(res.totalSignedDocuments).toBe(10);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/admin\/stats\/overview$/);
    expect((init.headers as Record<string, string>).Authorization).toBe(
      `Bearer ${token}`
    );
  });

  it("calls GET /admin/certificates with encoded query string", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ items: [], totalCount: 0 }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      })
    );
    vi.stubGlobal("fetch", fetchMock);

    await adminService.getAllCertificates({
      status: 1,
      search: "Cong Ty ABC",
      skipCount: 10,
      maxResultCount: 10,
    });

    const [url] = fetchMock.mock.calls[0] as [string];
    expect(url).toContain(
      "/admin/certificates?status=1&search=Cong+Ty+ABC&skipCount=10&maxResultCount=10"
    );
  });

  it("calls PUT /admin/certificates/{id}/revoke", async () => {
    tokenMemory.setAccessToken(createTestJwt());

    const fetchMock = vi.fn().mockResolvedValue(new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);

    await adminService.revokeAnyCertificate("cert-uuid-123", {
      reason: "Key compromised",
    });

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/admin\/certificates\/cert-uuid-123\/revoke$/);
    expect(init.method).toBe("PUT");
  });
});
