using AutoMapper;
using Microsoft.Extensions.Logging;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Contracts.Services;
using QuickSign.Domain.Certificates;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Certificates;

namespace QuickSign.Application.Services;

/// <summary>
/// Application service implementing digital certificate issuance, default selection, rotation, and revocation workflows.
/// Implements resilient compensating transactions to delete orphaned keys in Vault upon DB failure.
/// </summary>
public sealed class CertificateAppService : ICertificateAppService
{
    private readonly ICertificateManager _certificateManager;
    private readonly ICertificateRepository _certificateRepository;
    private readonly ICryptoEngineGrpcService _cryptoEngineGrpcService;
    private readonly ICurrentUserService _currentUserService;
    private readonly ICacheService _cacheService;
    private readonly IUnitOfWork _unitOfWork;
    private readonly IMapper _mapper;
    private readonly ILogger<CertificateAppService> _logger;

    public CertificateAppService(
        ICertificateManager certificateManager,
        ICertificateRepository certificateRepository,
        ICryptoEngineGrpcService cryptoEngineGrpcService,
        ICurrentUserService currentUserService,
        ICacheService cacheService,
        IUnitOfWork unitOfWork,
        IMapper mapper,
        ILogger<CertificateAppService> logger)
    {
        _certificateManager = certificateManager;
        _certificateRepository = certificateRepository;
        _cryptoEngineGrpcService = cryptoEngineGrpcService;
        _currentUserService = currentUserService;
        _cacheService = cacheService;
        _unitOfWork = unitOfWork;
        _mapper = mapper;
        _logger = logger;
    }

    public async Task<CertificateResponseDto> IssueCertificateAsync(
        IssueCertificateRequestDto request,
        CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();

        if (request.IsDefault && !request.NeverExpires)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertDefaultMustNotExpire,
                "Only non-expiring certificates can be set as default.",
                400);
        }

        // Validate signing appearance invariants before generating Vault cryptographic keys
        var appearance = MapAppearanceOrDefault(request.SigningAppearance);

        // Fail-fast quota pre-check so we never allocate Vault private keys when the user already has 5 active certs
        await _certificateManager.EnsureActiveLimitAsync(userId, cancellationToken);

        var certId = Guid.NewGuid();
        var validityDays = request.ValidityDays > 0 ? request.ValidityDays : 365;
        var validFrom = DateTimeOffset.UtcNow;
        var expiresAt = request.NeverExpires
            ? CertificateConsts.NeverExpiresUtc
            : validFrom.AddDays(validityDays);

        // 1. Generate asymmetric key pair via Go Crypto Engine (Stores Private Key in Vault)
        var keyMaterial = await _cryptoEngineGrpcService.GenerateCertificateKeyPairAsync(
            certId,
            userId,
            request.SubjectName,
            request.Algorithm.ToString(),
            validFrom,
            expiresAt,
            cancellationToken);

        // 2. Validate domain invariants and construct Certificate Aggregate Root
        Certificate certificate;
        try
        {
            certificate = await _certificateManager.CreateAsync(
                certId,
                userId,
                request.SubjectName,
                keyMaterial.SerialNumber,
                request.Algorithm,
                keyMaterial.PublicKeyPem,
                keyMaterial.VaultKeyPath,
                expiresAt,
                cancellationToken,
                _currentUserService.UserName,
                _currentUserService.Email,
                request.NeverExpires,
                request.IsDefault,
                bypassActiveLimit: false,
                signingAppearance: appearance);
        }
        catch
        {
            // Purge generated Vault key if domain validation (e.g. max active certs) rejects creation
            await TryPurgeVaultKeyAsync(keyMaterial.VaultKeyPath);
            throw;
        }

        // 3. Persist to PostgreSQL database with Compensating Transaction rollback safety
        Guid? previousDefaultId = null;
        try
        {
            if (request.IsDefault)
            {
                await _unitOfWork.ExecuteInTransactionAsync(async ct =>
                {
                    var existingDefault = await _certificateRepository.FindDefaultActiveByUserIdAsync(userId, ct);
                    if (existingDefault is not null)
                    {
                        previousDefaultId = existingDefault.Id;
                        existingDefault.UnmarkAsDefault();
                        _certificateRepository.Update(existingDefault);
                        // Flush unmark before inserting the new default to satisfy PostgreSQL partial unique index
                        await _unitOfWork.SaveChangesAsync(ct);
                    }

                    await _certificateRepository.InsertAsync(certificate, ct);
                    await _unitOfWork.SaveChangesAsync(ct);
                }, cancellationToken);
            }
            else
            {
                await _certificateRepository.InsertAsync(certificate, cancellationToken);
                await _unitOfWork.SaveChangesAsync(cancellationToken);
            }

            if (previousDefaultId.HasValue)
            {
                await _cacheService.RemoveAsync($"cert:{previousDefaultId.Value}", cancellationToken);
            }

            _logger.LogInformation("Successfully issued Certificate {CertId} for User {UserId}.", certId, userId);
            return _mapper.Map<CertificateResponseDto>(certificate);
        }
        catch (Exception ex)
        {
            _logger.LogError(ex, "Failed to persist Certificate {CertId} to PostgreSQL. Triggering Compensating Transaction to clean Vault key.", certId);

            // Execute compensating transaction: Delete the private key from Vault to prevent orphan keys
            await TryPurgeVaultKeyAsync(keyMaterial.VaultKeyPath);

            throw new BusinessException(
                QuickSignDomainErrorCodes.DatabaseError,
                "Failed to save certificate metadata. Cryptographic keys have been securely purged. Please try again.",
                500,
                innerException: ex);
        }
    }

    public async Task<CertificateResponseDto> SetDefaultCertificateAsync(
        Guid certificateId,
        CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var certificate = await _certificateRepository.GetByIdAsync(certificateId, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.CertNotFound,
                "Certificate not found.",
                404);

        if (certificate.UserId != userId)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.UnauthorizedCertificateAccess,
                "You are not authorized to modify this certificate.",
                403);
        }

        if (certificate.Status != CertificateStatusType.Active)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertInactive,
                "Only active certificates can be set as default.",
                400);
        }

        if (!certificate.NeverExpires)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertDefaultMustNotExpire,
                "Only non-expiring certificates can be set as default.",
                400);
        }

        if (certificate.IsDefault)
        {
            return _mapper.Map<CertificateResponseDto>(certificate);
        }

        Guid? previousDefaultId = null;
        await _unitOfWork.ExecuteInTransactionAsync(async ct =>
        {
            var existingDefault = await _certificateRepository.FindDefaultActiveByUserIdAsync(userId, ct);
            if (existingDefault is not null && existingDefault.Id != certificate.Id)
            {
                previousDefaultId = existingDefault.Id;
                existingDefault.UnmarkAsDefault();
                _certificateRepository.Update(existingDefault);
                // Flush unmark first so the partial unique index constraint never collides
                await _unitOfWork.SaveChangesAsync(ct);
            }

            certificate.MarkAsDefault();
            _certificateRepository.Update(certificate);
            await _unitOfWork.SaveChangesAsync(ct);
        }, cancellationToken);

        if (previousDefaultId.HasValue)
        {
            await _cacheService.RemoveAsync($"cert:{previousDefaultId.Value}", cancellationToken);
        }
        await _cacheService.RemoveAsync($"cert:{certificate.Id}", cancellationToken);

        _logger.LogInformation("Certificate {CertId} set as default for User {UserId}.", certificateId, userId);
        return _mapper.Map<CertificateResponseDto>(certificate);
    }

    public async Task<RotateCertificateResponseDto> RotateDefaultCertificateAsync(
        Guid certificateId,
        RotateCertificateRequestDto request,
        CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var oldCertificate = await _certificateRepository.GetByIdAsync(certificateId, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.CertNotFound,
                "Certificate not found.",
                404);

        if (oldCertificate.UserId != userId)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.UnauthorizedCertificateAccess,
                "You are not authorized to rotate this certificate.",
                403);
        }

        if (oldCertificate.Status != CertificateStatusType.Active)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertInactive,
                "Only active certificates can be rotated.",
                400);
        }

        if (!oldCertificate.IsDefault)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertNotDefault,
                "Only the current default certificate can be rotated.",
                400);
        }

        var invalidatedFrom = request.InvalidatedFrom ?? DateTimeOffset.UtcNow;
        if (invalidatedFrom < oldCertificate.CreatedAt)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidRevocationTimestamp,
                "Invalidation timestamp cannot be earlier than certificate creation time.",
                400);
        }

        if (invalidatedFrom > DateTimeOffset.UtcNow.AddSeconds(5))
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidRevocationTimestamp,
                "Invalidation timestamp cannot be in the future.",
                400);
        }

        var reason = string.IsNullOrWhiteSpace(request.Reason)
            ? "Default certificate rotated"
            : request.Reason.Trim();
        var newAlgorithm = request.Algorithm ?? oldCertificate.Algorithm;
        var newSubjectName = string.IsNullOrWhiteSpace(request.SubjectName)
            ? oldCertificate.SubjectName
            : request.SubjectName.Trim();

        var newCertId = Guid.NewGuid();
        var validFrom = DateTimeOffset.UtcNow;
        var expiresAt = CertificateConsts.NeverExpiresUtc;

        // 1. Generate replacement key pair in Go Crypto Engine + Vault before touching DB
        var keyMaterial = await _cryptoEngineGrpcService.GenerateCertificateKeyPairAsync(
            newCertId,
            userId,
            newSubjectName,
            newAlgorithm.ToString(),
            validFrom,
            expiresAt,
            cancellationToken);

        // 2. Construct new non-expiring default certificate (bypass active quota because net active count change is 0)
        Certificate newCertificate;
        try
        {
            newCertificate = await _certificateManager.CreateAsync(
                newCertId,
                userId,
                newSubjectName,
                keyMaterial.SerialNumber,
                newAlgorithm,
                keyMaterial.PublicKeyPem,
                keyMaterial.VaultKeyPath,
                expiresAt,
                cancellationToken,
                _currentUserService.UserName ?? oldCertificate.OwnerUserName,
                _currentUserService.Email ?? oldCertificate.OwnerEmail,
                neverExpires: true,
                isDefault: true,
                bypassActiveLimit: true,
                signingAppearance: oldCertificate.SigningAppearance);
        }
        catch
        {
            await TryPurgeVaultKeyAsync(keyMaterial.VaultKeyPath);
            throw;
        }

        // 3. Atomically revoke old default (releasing unique slot) and insert replacement default
        try
        {
            await _unitOfWork.ExecuteInTransactionAsync(async ct =>
            {
                oldCertificate.Revoke(invalidatedFrom, reason);
                _certificateRepository.Update(oldCertificate);
                await _unitOfWork.SaveChangesAsync(ct);

                await _certificateRepository.InsertAsync(newCertificate, ct);
                await _unitOfWork.SaveChangesAsync(ct);
            }, cancellationToken);
        }
        catch (Exception ex)
        {
            _logger.LogError(ex, "Failed to rotate default Certificate {OldCertId}. Rolling back new Vault key {NewCertId}.", certificateId, newCertId);
            await TryPurgeVaultKeyAsync(keyMaterial.VaultKeyPath);

            throw new BusinessException(
                QuickSignDomainErrorCodes.DatabaseError,
                "Failed to rotate default certificate. Please try again.",
                500,
                innerException: ex);
        }

        // 4. Post-commit cache invalidation and best-effort Vault purge of the compromised/old private key
        await _cacheService.RemoveAsync($"cert:{oldCertificate.Id}", cancellationToken);
        await TryPurgeVaultKeyAsync(oldCertificate.VaultKeyPath);

        _logger.LogInformation(
            "Default Certificate {OldCertId} rotated to {NewCertId} for User {UserId}.",
            oldCertificate.Id,
            newCertificate.Id,
            userId);

        return new RotateCertificateResponseDto
        {
            RevokedCertificateId = oldCertificate.Id,
            NewDefaultCertificate = _mapper.Map<CertificateResponseDto>(newCertificate)
        };
    }

    public async Task<CertificateResponseDto> UpdateAppearanceAsync(
        Guid certificateId,
        UpdateCertificateAppearanceRequestDto request,
        CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var certificate = await _certificateRepository.GetByIdAsync(certificateId, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.CertNotFound,
                "Certificate not found.",
                404);

        if (certificate.UserId != userId)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.UnauthorizedCertificateAccess,
                "You are not authorized to modify this certificate.",
                403);
        }

        if (request.SigningAppearance is null)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.InvalidSigningAppearance,
                "Signing appearance configuration is required.",
                400);
        }

        var appearance = MapAppearanceOrDefault(request.SigningAppearance);
        certificate.UpdateSigningAppearance(appearance);

        _certificateRepository.Update(certificate);
        await _unitOfWork.SaveChangesAsync(cancellationToken);

        await _cacheService.RemoveAsync($"cert:{certificate.Id}", cancellationToken);

        _logger.LogInformation("Updated signing appearance for Certificate {CertId} by User {UserId}.", certificateId, userId);
        return _mapper.Map<CertificateResponseDto>(certificate);
    }

    public async Task RevokeCertificateAsync(
        Guid certificateId,
        RevokeCertificateRequestDto request,
        CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var certificate = await _certificateRepository.GetByIdAsync(certificateId, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.CertNotFound,
                "Certificate not found.",
                404);

        // Check ownership or Admin role
        if (certificate.UserId != userId && !_currentUserService.IsAdmin)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.UnauthorizedCertificateAccess,
                "You are not authorized to revoke this certificate.",
                403);
        }

        // Regular users cannot directly revoke their default certificate; they must rotate or switch default first.
        // Administrators retain emergency revocation capability when an account is compromised.
        if (certificate.IsDefault && !_currentUserService.IsAdmin)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.CertDefaultCannotRevoke,
                "Default certificate cannot be revoked directly. Please rotate it or set another non-expiring certificate as default first.",
                400);
        }

        var wasDefault = certificate.IsDefault;
        Guid? promotedCertId = null;

        if (wasDefault)
        {
            await _unitOfWork.ExecuteInTransactionAsync(async ct =>
            {
                certificate.Revoke(request.InvalidatedFrom ?? DateTimeOffset.UtcNow, request.Reason);
                _certificateRepository.Update(certificate);
                await _unitOfWork.SaveChangesAsync(ct);

                var fallback = await _certificateRepository.FindLatestActiveNeverExpiringByUserIdAsync(
                    certificate.UserId,
                    certificate.Id,
                    ct);
                if (fallback is not null)
                {
                    fallback.MarkAsDefault();
                    _certificateRepository.Update(fallback);
                    await _unitOfWork.SaveChangesAsync(ct);
                    promotedCertId = fallback.Id;
                }
            }, cancellationToken);
        }
        else
        {
            certificate.Revoke(request.InvalidatedFrom ?? DateTimeOffset.UtcNow, request.Reason);
            _certificateRepository.Update(certificate);
            await _unitOfWork.SaveChangesAsync(cancellationToken);
        }

        // Invalidate Redis cache entry if present and best-effort purge revoked private key from Vault
        await _cacheService.RemoveAsync($"cert:{certificateId}", cancellationToken);
        if (promotedCertId.HasValue)
        {
            await _cacheService.RemoveAsync($"cert:{promotedCertId.Value}", cancellationToken);
        }
        await TryPurgeVaultKeyAsync(certificate.VaultKeyPath);

        _logger.LogInformation("Certificate {CertId} successfully revoked by User {UserId}.", certificateId, userId);
    }

    public async Task<CertificateResponseDto?> EnsureDefaultCertificateAsync(
        string userId,
        string? userName = null,
        string? email = null,
        CancellationToken cancellationToken = default)
    {
        if (string.IsNullOrWhiteSpace(userId))
        {
            return null;
        }

        var normalizedUserId = userId.Trim();
        var existing = await _certificateRepository.FindDefaultActiveByUserIdAsync(normalizedUserId, cancellationToken);
        if (existing is not null)
        {
            return _mapper.Map<CertificateResponseDto>(existing);
        }

        var certId = Guid.NewGuid();
        var subjectName = BuildDefaultSubjectName(userName, email);
        var validFrom = DateTimeOffset.UtcNow;
        var expiresAt = CertificateConsts.NeverExpiresUtc;

        var keyMaterial = await _cryptoEngineGrpcService.GenerateCertificateKeyPairAsync(
            certId,
            normalizedUserId,
            subjectName,
            KeyAlgorithmType.Rsa2048.ToString(),
            validFrom,
            expiresAt,
            cancellationToken);

        Certificate certificate;
        try
        {
            certificate = await _certificateManager.CreateAsync(
                certId,
                normalizedUserId,
                subjectName,
                keyMaterial.SerialNumber,
                KeyAlgorithmType.Rsa2048,
                keyMaterial.PublicKeyPem,
                keyMaterial.VaultKeyPath,
                expiresAt,
                cancellationToken,
                userName,
                email,
                neverExpires: true,
                isDefault: true,
                bypassActiveLimit: true,
                signingAppearance: SigningAppearance.CreateDefault());
        }
        catch
        {
            await TryPurgeVaultKeyAsync(keyMaterial.VaultKeyPath);
            throw;
        }

        try
        {
            await _certificateRepository.InsertAsync(certificate, cancellationToken);
            await _unitOfWork.SaveChangesAsync(cancellationToken);

            _logger.LogInformation(
                "Auto-provisioned non-expiring default Certificate {CertId} for User {UserId}.",
                certId,
                normalizedUserId);

            return _mapper.Map<CertificateResponseDto>(certificate);
        }
        catch (Exception ex)
        {
            // Clean up duplicate Vault key first, then check whether a concurrent request already created the default cert
            await TryPurgeVaultKeyAsync(keyMaterial.VaultKeyPath);

            var winner = await _certificateRepository.FindDefaultActiveByUserIdAsync(normalizedUserId, cancellationToken);
            if (winner is not null)
            {
                _logger.LogInformation(
                    "Concurrent auto-provisioning resolved for User {UserId}; reusing Certificate {CertId}.",
                    normalizedUserId,
                    winner.Id);
                return _mapper.Map<CertificateResponseDto>(winner);
            }

            _logger.LogWarning(ex, "Failed to auto-provision default certificate for User {UserId}.", normalizedUserId);
            throw;
        }
    }

    public async Task<IReadOnlyList<CertificateResponseDto>> GetMyCertificatesAsync(CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();

        try
        {
            await EnsureDefaultCertificateAsync(
                userId,
                _currentUserService.UserName,
                _currentUserService.Email,
                cancellationToken);
        }
        catch (Exception ex)
        {
            // Best-effort fallback so users can still inspect existing certificates even if Vault is temporarily unreachable
            _logger.LogWarning(ex, "Best-effort default certificate auto-provisioning failed for User {UserId}.", userId);
        }

        var certificates = await _certificateRepository.GetListByUserIdAsync(userId, cancellationToken);
        return _mapper.Map<IReadOnlyList<CertificateResponseDto>>(certificates);
    }

    public async Task<CertificateResponseDto> GetByIdAsync(Guid certificateId, CancellationToken cancellationToken = default)
    {
        var userId = _currentUserService.GetRequiredUserId();
        var certificate = await _certificateRepository.GetByIdAsync(certificateId, cancellationToken)
            ?? throw new BusinessException(
                QuickSignDomainErrorCodes.CertNotFound,
                "Certificate not found.",
                404);

        if (certificate.UserId != userId && !_currentUserService.IsAdmin)
        {
            throw new BusinessException(
                QuickSignDomainErrorCodes.UnauthorizedCertificateAccess,
                "You are not authorized to access this certificate.",
                403);
        }

        return _mapper.Map<CertificateResponseDto>(certificate);
    }

    private static SigningAppearance MapAppearanceOrDefault(SigningAppearanceDto? dto)
    {
        if (dto is null)
        {
            return SigningAppearance.CreateDefault();
        }

        var customPaper = dto.CustomPaper is null
            ? null
            : new CustomPaperDimensions(dto.CustomPaper.WidthPt, dto.CustomPaper.HeightPt);

        var coordinate = dto.Coordinate is null
            ? CoordinatePlacement.CreateDefault()
            : new CoordinatePlacement(
                dto.Coordinate.PageTarget,
                dto.Coordinate.XRatio,
                dto.Coordinate.YRatio,
                dto.Coordinate.WidthPt,
                dto.Coordinate.HeightPt);

        var margin = dto.Margin is null
            ? MarginPlacement.CreateDefault()
            : new MarginPlacement(
                dto.Margin.Edge,
                dto.Margin.OffsetPt,
                dto.Margin.PageScope,
                dto.Margin.ShowQr);

        return new SigningAppearance(
            dto.PaperSize,
            customPaper,
            dto.Mode,
            coordinate,
            margin,
            dto.IncludeVerifyLink);
    }

    private static string BuildDefaultSubjectName(string? userName, string? email)
    {
        var cn = !string.IsNullOrWhiteSpace(userName)
            ? userName.Trim()
            : !string.IsNullOrWhiteSpace(email)
                ? email.Trim()
                : "QuickSign User";

        // Keep SubjectName safely within CertificateConsts.MaxSubjectNameLength
        var subject = $"CN={cn}, O=QuickSign";
        return subject.Length <= CertificateConsts.MaxSubjectNameLength
            ? subject
            : subject[..CertificateConsts.MaxSubjectNameLength];
    }

    private async Task TryPurgeVaultKeyAsync(string vaultKeyPath)
    {
        try
        {
            await _cryptoEngineGrpcService.DeleteCertificateKeyPairAsync(vaultKeyPath, CancellationToken.None);
        }
        catch (Exception ex)
        {
            _logger.LogWarning(ex, "Best-effort Vault private key purge failed for path '{VaultKeyPath}'.", vaultKeyPath);
        }
    }
}
