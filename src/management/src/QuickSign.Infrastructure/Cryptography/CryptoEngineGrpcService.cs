using Grpc.Core;
using Grpc.Net.Client;
using Microsoft.Extensions.Configuration;
using Microsoft.Extensions.Hosting;
using Microsoft.Extensions.Logging;
using Polly;
using Polly.Retry;
using QuickSign.Application.Contracts.DTOs.Admin;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Shared;
using QuickSign.Infrastructure.Cryptography.Protos;

namespace QuickSign.Infrastructure.Cryptography;

/// <summary>
/// Client gateway communicating with Go Crypto Engine over gRPC.
/// Implements resilient Polly retry and Compensating Transaction rollback per ADR 0001.
/// </summary>
public sealed class CryptoEngineGrpcService : ICryptoEngineGrpcService
{
    public const string InternalAuthHeaderName = "x-internal-auth";

    private readonly CryptoEngineService.CryptoEngineServiceClient _client;
    private readonly ILogger<CryptoEngineGrpcService> _logger;
    private readonly AsyncRetryPolicy _idempotentRetryPolicy;
    private readonly AsyncRetryPolicy _keygenRetryPolicy;
    private readonly string? _grpcSharedSecret;

    public CryptoEngineGrpcService(
        IConfiguration configuration,
        IHostEnvironment environment,
        ILogger<CryptoEngineGrpcService> logger)
    {
        _logger = logger;

        var endpoint = configuration["CryptoEngine:GrpcEndpoint"];
        if (string.IsNullOrWhiteSpace(endpoint))
        {
            throw new InvalidOperationException("Configuration 'CryptoEngine:GrpcEndpoint' is required and cannot be empty.");
        }
        _grpcSharedSecret = configuration["CryptoEngine:GrpcSharedSecret"]?.Trim();
        if (!environment.IsDevelopment() && string.IsNullOrWhiteSpace(_grpcSharedSecret))
        {
            throw new InvalidOperationException("Configuration 'CryptoEngine:GrpcSharedSecret' is required in non-development environments.");
        }

        var channel = GrpcChannel.ForAddress(endpoint);
        _client = new CryptoEngineService.CryptoEngineServiceClient(channel);

        // Idempotent operations (deletes) may safely retry both Unavailable and DeadlineExceeded.
        _idempotentRetryPolicy = Policy
            .Handle<RpcException>(ex => ex.StatusCode == StatusCode.Unavailable || ex.StatusCode == StatusCode.DeadlineExceeded)
            .WaitAndRetryAsync(3, retryAttempt => TimeSpan.FromMilliseconds(200 * Math.Pow(2, retryAttempt)),
                (exception, timeSpan, attempt, context) =>
                {
                    _logger.LogWarning("Idempotent gRPC call to Go Crypto Engine failed. Attempt {Attempt} after {Delay}ms. Exception: {Message}",
                        attempt, timeSpan.TotalMilliseconds, exception.Message);
                });

        // Key generation is non-idempotent on timeout: never retry DeadlineExceeded to avoid Vault key state drift.
        _keygenRetryPolicy = Policy
            .Handle<RpcException>(ex => ex.StatusCode == StatusCode.Unavailable)
            .WaitAndRetryAsync(2, retryAttempt => TimeSpan.FromMilliseconds(200 * Math.Pow(2, retryAttempt)),
                (exception, timeSpan, attempt, context) =>
                {
                    _logger.LogWarning("Keygen gRPC call to Go Crypto Engine unavailable. Attempt {Attempt} after {Delay}ms. Exception: {Message}",
                        attempt, timeSpan.TotalMilliseconds, exception.Message);
                });
    }

    public async Task<GeneratedKeyMaterialDto> GenerateCertificateKeyPairAsync(
        Guid certificateId,
        string userId,
        string subjectName,
        string algorithm,
        DateTimeOffset validFrom,
        DateTimeOffset expiresAt,
        CancellationToken cancellationToken = default)
    {
        var request = new GenerateKeyRequest
        {
            CertificateId = certificateId.ToString(),
            UserId = userId,
            SubjectName = subjectName,
            Algorithm = algorithm,
            ValidFromUnix = validFrom.ToUnixTimeSeconds(),
            ExpiresAtUnix = expiresAt.ToUnixTimeSeconds()
        };

        try
        {
            var headers = BuildAuthMetadata();
            var response = await _keygenRetryPolicy.ExecuteAsync(async () =>
                await _client.GenerateCertificateKeyPairAsync(request, headers: headers, cancellationToken: cancellationToken));

            if (!response.Success)
            {
                _logger.LogError("Go Crypto Engine failed to generate key pair: {Error}", response.ErrorMessage);
                throw new BusinessException(
                    QuickSignDomainErrorCodes.CertKeygenFailed,
                    $"Failed to generate cryptographic key pair: {response.ErrorMessage}",
                    500);
            }

            return new GeneratedKeyMaterialDto
            {
                SerialNumber = response.SerialNumber,
                PublicKeyPem = response.PublicKeyPem,
                VaultKeyPath = response.VaultKeyPath
            };
        }
        catch (BusinessException)
        {
            throw;
        }
        catch (RpcException ex)
        {
            _logger.LogError(ex, "gRPC transport failure calling Go Crypto Engine GenerateCertificateKeyPair.");
            throw new BusinessException(
                QuickSignDomainErrorCodes.ServiceUnavailable,
                "Cryptographic signing engine is temporarily unavailable.",
                503,
                innerException: ex);
        }
    }

    public async Task<bool> DeleteCertificateKeyPairAsync(
        string vaultKeyPath,
        CancellationToken cancellationToken = default)
    {
        var request = new DeleteKeyRequest
        {
            VaultKeyPath = vaultKeyPath
        };

        try
        {
            _logger.LogInformation("Triggering Compensating Transaction: Deleting orphaned key at {VaultPath} from Vault.", vaultKeyPath);

            var headers = BuildAuthMetadata();
            var response = await _idempotentRetryPolicy.ExecuteAsync(async () =>
                await _client.DeleteCertificateKeyPairAsync(request, headers: headers, cancellationToken: cancellationToken));

            if (!response.Success)
            {
                _logger.LogCritical("Compensating Transaction FAILED: Unable to delete key at {VaultPath}. Message: {Message}",
                    vaultKeyPath, response.Message);
                return false;
            }

            _logger.LogInformation("Compensating Transaction SUCCESS: Key at {VaultPath} deleted from Vault.", vaultKeyPath);
            return true;
        }
        catch (Exception ex)
        {
            _logger.LogCritical(ex, "Compensating Transaction FAILED with exception for Vault path {VaultPath}.", vaultKeyPath);
            return false;
        }
    }

    public async Task<DeleteSignedDocumentsResultDto> DeleteSignedDocumentsAsync(
        IReadOnlyCollection<string> storagePaths,
        CancellationToken cancellationToken = default)
    {
        if (storagePaths == null || storagePaths.Count == 0)
        {
            return new DeleteSignedDocumentsResultDto
            {
                Success = true,
                DeletedPaths = [],
                FailedPaths = []
            };
        }

        var request = new DeleteSignedDocumentsRequest();
        request.StoragePaths.AddRange(storagePaths);

        try
        {
            var headers = BuildAuthMetadata();
            var response = await _idempotentRetryPolicy.ExecuteAsync(async () =>
                await _client.DeleteSignedDocumentsAsync(request, headers: headers, cancellationToken: cancellationToken));

            return new DeleteSignedDocumentsResultDto
            {
                Success = response.Success,
                DeletedPaths = response.DeletedPaths.ToArray(),
                FailedPaths = response.FailedPaths.ToArray(),
                ErrorMessage = string.IsNullOrWhiteSpace(response.ErrorMessage) ? null : response.ErrorMessage
            };
        }
        catch (RpcException ex)
        {
            _logger.LogError(ex, "gRPC transport failure calling Go Crypto Engine DeleteSignedDocuments for {Count} objects.", storagePaths.Count);
            throw new BusinessException(
                QuickSignDomainErrorCodes.StorageCleanupFailed,
                "Unable to communicate with Crypto Engine S3 storage cleanup service.",
                503,
                innerException: ex);
        }
    }

    public Metadata? BuildAuthMetadata()
    {
        if (string.IsNullOrWhiteSpace(_grpcSharedSecret))
        {
            return null;
        }

        return new Metadata
        {
            { InternalAuthHeaderName, _grpcSharedSecret }
        };
    }
}
