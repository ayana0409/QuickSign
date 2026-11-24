import { describe, it, expect } from "vitest";
import {
  decodeJwsPayload,
  extractJwsToken,
} from "@/features/verification/utils/jws-input";

describe("extractJwsToken", () => {
  it("extracts a compact 3-part JWS string", () => {
    const token = "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiIxMjMifQ.c2lnbmF0dXJl";
    expect(extractJwsToken(`  ${token}  `)).toBe(token);
  });

  it("extracts JWS from JSON wrapper output", () => {
    const token = "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiIxMjMifQ.c2lnbmF0dXJl";
    const json = JSON.stringify({ jws: token, documentCode: "DOC-2026-6AB19FD9" });
    expect(extractJwsToken(json)).toBe(token);
  });

  it("rejects invalid or incomplete strings", () => {
    expect(extractJwsToken("")).toBeNull();
    expect(extractJwsToken("only.two")).toBeNull();
    expect(extractJwsToken("not base64!.payload.sig")).toBeNull();
    expect(extractJwsToken("{bad json")).toBeNull();
  });

  it("decodes UTF-8 JSON payload into key-value entries and formatted JSON", () => {
    const header = Buffer.from(JSON.stringify({ alg: "RS256" })).toString("base64url");
    const payload = Buffer.from(
      JSON.stringify({
        hoTen: "Nguyễn Văn A",
        soTien: 12500000,
        meta: { capBac: "Xuất sắc" },
      }),
      "utf-8"
    ).toString("base64url");
    const jws = `${header}.${payload}.c2ln`;

    const decoded = decodeJwsPayload(jws);
    expect(decoded).not.toBeNull();
    expect(decoded?.entries).toEqual([
      { key: "hoTen", value: "Nguyễn Văn A" },
      { key: "soTien", value: "12500000" },
      { key: "meta", value: '{"capBac":"Xuất sắc"}' },
    ]);
    expect(decoded?.formattedJson).toContain('"hoTen": "Nguyễn Văn A"');
  });

  it("decodes non-JSON plain text JWS payload safely", () => {
    const header = Buffer.from(JSON.stringify({ alg: "RS256" })).toString("base64url");
    const payload = Buffer.from("Plain text statement", "utf-8").toString("base64url");
    const decoded = decodeJwsPayload(`${header}.${payload}.c2ln`);

    expect(decoded).not.toBeNull();
    expect(decoded?.rawText).toBe("Plain text statement");
    expect(decoded?.entries).toBeNull();
    expect(decoded?.formattedJson).toBeNull();
  });
});
