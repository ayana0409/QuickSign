using AutoMapper;
using FluentAssertions;
using Microsoft.Extensions.Logging;
using Moq;
using QuickSign.Application.Contracts.DTOs.Certificates;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Mappings;
using QuickSign.Application.Services;
using QuickSign.Domain.Certificates;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Certificates;
using Xunit;

namespace QuickSign.Application.Tests.Certificates;

public class CertificateAppServiceTests
{
    private readonly Mock<ICertificateManager> _certificateManagerMock = new();
    private readonly Mock<ICertificateRepository> _certificateRepositoryMock = new();
    private readonly Mock<ICryptoEngineGrpcService> _cryptoEngineGrpcServiceMock = new();
    private readonly Mock<ICurrentUserService> _currentUserServiceMock = new();
    private readonly Mock<ICacheService> _cacheServiceMock = new();
    private readonly Mock<IUnitOfWork> _unitOfWorkMock = new();
    private readonly Mock<ILogger<CertificateAppService>> _loggerMock = new();
    private readonly Mock<IMapper> _mapperMock = new();

    private const string CurrentUserId = "usr_01HXYZ987654321";

    public CertificateAppServiceTests()
    {
        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns(CurrentUserId);
        _unitOfWorkMock
            .Setup(u => u.ExecuteInTransactionAsync(It.IsAny<Func<CancellationToken, Task>>(), It.IsAny<CancellationToken>()))
            .Returns<Func<CancellationToken, Task>, CancellationToken>((action, ct) => action(ct));
    }

    private CertificateAppService CreateService()
    {
        return new CertificateAppService(
            _certificateManagerMock.Object,
            _certificateRepositoryMock.Object,
            _cryptoEngineGrpcServiceMock.Object,
            _currentUserServiceMock.Object,
            _cacheServiceMock.Object,
            _unitOfWorkMock.Object,
            _mapperMock.Object,
            _loggerMock.Object
        );
    }

    [Fact]
    public async Task IssueCertificateAsync_WhenDbFailsToSave_ShouldTriggerCompensatingTransactionToDeleteKeyFromVault()
    {
        // Arrange: TC-APP-01
        var request = new IssueCertificateRequestDto
        {
            SubjectName = "CN=Test Organization, O=Company, C=VN",
            Algorithm = KeyAlgorithmType.Rsa2048,
            ValidityDays = 365
        };

        const string vaultPath = "secret/data/users/usr_01HXYZ987654321/keys/cert-test";
        var generatedKeys = new GeneratedKeyMaterialDto
        {
            VaultKeyPath = vaultPath,
            PublicKeyPem = "-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A\n-----END PUBLIC KEY-----",
            SerialNumber = "4A7B8C9D"
        };

        _cryptoEngineGrpcServiceMock
            .Setup(c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                request.SubjectName,
                request.Algorithm.ToString(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>()))
            .ReturnsAsync(generatedKeys);

        var sampleCert = new Certificate(
            id: Guid.NewGuid(),
            userId: CurrentUserId,
            subjectName: request.SubjectName,
            serialNumber: generatedKeys.SerialNumber,
            algorithm: request.Algorithm,
            publicKeyPem: generatedKeys.PublicKeyPem,
            vaultKeyPath: vaultPath,
            expiresAt: DateTimeOffset.UtcNow.AddDays(365)
        );

        _certificateManagerMock
            .Setup(m => m.CreateAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                request.SubjectName,
                generatedKeys.SerialNumber,
                request.Algorithm,
                generatedKeys.PublicKeyPem,
                vaultPath,
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>(),
                It.IsAny<string?>(),
                It.IsAny<string?>(),
                It.IsAny<bool>(),
                It.IsAny<bool>(),
                It.IsAny<bool>(),
                It.IsAny<SigningAppearance?>()))
            .ReturnsAsync(sampleCert);

        // Simulate PostgreSQL database commit failure
        _unitOfWorkMock
            .Setup(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()))
            .ThrowsAsync(new InvalidOperationException("PostgreSQL connection lost."));

        var service = CreateService();

        // Act
        var act = async () => await service.IssueCertificateAsync(request);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.DatabaseError);
        ex.Which.HttpStatus.Should().Be(500);

        // Verify Compensating Transaction was called to delete the key from Vault
        _cryptoEngineGrpcServiceMock.Verify(
            c => c.DeleteCertificateKeyPairAsync(vaultPath, CancellationToken.None),
            Times.Once,
            "Compensating transaction must be invoked to purge orphaned keys from Vault upon DB failure.");
    }

    [Fact]
    public async Task RevokeCertificateAsync_WhenNonAdminRevokesOtherUserCert_ShouldThrowUnauthorizedCertificateAccess()
    {
        // Arrange: TC-APP-02
        const string otherUserId = "usr_OTHER_USER_999";
        var certId = Guid.NewGuid();

        var certificate = new Certificate(
            id: certId,
            userId: otherUserId, // Owned by another user
            subjectName: "CN=Other User Key, C=VN",
            serialNumber: "SN-OTHER-01",
            algorithm: KeyAlgorithmType.Rsa2048,
            publicKeyPem: "-----BEGIN PUBLIC KEY-----\nKEY\n-----END PUBLIC KEY-----",
            vaultKeyPath: "secret/data/users/other/keys/k1",
            expiresAt: DateTimeOffset.UtcNow.AddDays(355)
        );

        _currentUserServiceMock.Setup(s => s.IsInRole("Admin")).Returns(false);
        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(certId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(certificate);

        var request = new RevokeCertificateRequestDto
        {
            Reason = "Unauthorized revocation attempt",
            InvalidatedFrom = DateTimeOffset.UtcNow
        };

        var service = CreateService();

        // Act
        var act = async () => await service.RevokeCertificateAsync(certId, request);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.UnauthorizedCertificateAccess);
        ex.Which.HttpStatus.Should().Be(403);

        // Ensure no DB changes or cache invalidation occurred
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Never);
        _cacheServiceMock.Verify(c => c.RemoveAsync(It.IsAny<string>(), It.IsAny<CancellationToken>()), Times.Never);
    }

    [Fact]
    public async Task RevokeCertificateAsync_WhenOwnerRevokes_ShouldSucceedAndInvalidateCache()
    {
        // Arrange
        var certId = Guid.NewGuid();
        var certificate = new Certificate(
            id: certId,
            userId: CurrentUserId, // Owned by current user
            subjectName: "CN=My Key, C=VN",
            serialNumber: "SN-MY-01",
            algorithm: KeyAlgorithmType.Rsa2048,
            publicKeyPem: "-----BEGIN PUBLIC KEY-----\nKEY\n-----END PUBLIC KEY-----",
            vaultKeyPath: "secret/data/users/my/keys/k1",
            expiresAt: DateTimeOffset.UtcNow.AddDays(360)
        );

        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(certId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(certificate);

        var request = new RevokeCertificateRequestDto
        {
            Reason = "Key rotated",
            InvalidatedFrom = DateTimeOffset.UtcNow
        };

        var service = CreateService();

        // Act
        await service.RevokeCertificateAsync(certId, request);

        // Assert
        certificate.Status.Should().Be(CertificateStatusType.Revoked);
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Once);
        _cacheServiceMock.Verify(c => c.RemoveAsync($"cert:{certId}", It.IsAny<CancellationToken>()), Times.Once);
    }

    [Fact]
    public async Task IssueCertificateAsync_WhenValid_ShouldPersistAndReturnDto()
    {
        // Arrange
        var request = new IssueCertificateRequestDto
        {
            SubjectName = "CN=Valid Signer, C=VN",
            Algorithm = KeyAlgorithmType.Rsa2048,
            ValidityDays = 365
        };

        const string vaultPath = "secret/data/users/usr_01HXYZ987654321/keys/cert-valid";
        var generatedKeys = new GeneratedKeyMaterialDto
        {
            VaultKeyPath = vaultPath,
            PublicKeyPem = "-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A\n-----END PUBLIC KEY-----",
            SerialNumber = "VALID-SERIAL-123"
        };

        _cryptoEngineGrpcServiceMock
            .Setup(c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                request.SubjectName,
                request.Algorithm.ToString(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>()))
            .ReturnsAsync(generatedKeys);

        var sampleCert = new Certificate(
            id: Guid.NewGuid(),
            userId: CurrentUserId,
            subjectName: request.SubjectName,
            serialNumber: generatedKeys.SerialNumber,
            algorithm: request.Algorithm,
            publicKeyPem: generatedKeys.PublicKeyPem,
            vaultKeyPath: vaultPath,
            expiresAt: DateTimeOffset.UtcNow.AddDays(365)
        );

        _certificateManagerMock
            .Setup(m => m.CreateAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                request.SubjectName,
                generatedKeys.SerialNumber,
                request.Algorithm,
                generatedKeys.PublicKeyPem,
                vaultPath,
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>(),
                It.IsAny<string?>(),
                It.IsAny<string?>(),
                It.IsAny<bool>(),
                It.IsAny<bool>(),
                It.IsAny<bool>(),
                It.IsAny<SigningAppearance?>()))
            .ReturnsAsync(sampleCert);

        var expectedDto = new CertificateResponseDto
        {
            Id = sampleCert.Id,
            UserId = sampleCert.UserId,
            SubjectName = sampleCert.SubjectName,
            SerialNumber = sampleCert.SerialNumber,
            Algorithm = sampleCert.Algorithm,
            PublicKeyPem = sampleCert.PublicKeyPem,
            Status = sampleCert.Status,
            ExpiresAt = sampleCert.ExpiresAt,
            CreatedAt = sampleCert.CreatedAt
        };

        _mapperMock.Setup(m => m.Map<CertificateResponseDto>(sampleCert)).Returns(expectedDto);

        var service = CreateService();

        // Act
        var result = await service.IssueCertificateAsync(request);

        // Assert
        result.Should().NotBeNull();
        result.Id.Should().Be(sampleCert.Id);
        result.SubjectName.Should().Be(request.SubjectName);
        _certificateRepositoryMock.Verify(r => r.InsertAsync(sampleCert, It.IsAny<CancellationToken>()), Times.Once);
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Once);
        _cryptoEngineGrpcServiceMock.Verify(c => c.DeleteCertificateKeyPairAsync(It.IsAny<string>(), It.IsAny<CancellationToken>()), Times.Never);
    }

    [Fact]
    public async Task IssueCertificateAsync_WhenIsDefaultTrueAndNeverExpiresFalse_ShouldThrowCertDefaultMustNotExpire()
    {
        // Arrange
        var request = new IssueCertificateRequestDto
        {
            SubjectName = "CN=Expiring Default, C=VN",
            Algorithm = KeyAlgorithmType.Rsa2048,
            ValidityDays = 365,
            NeverExpires = false,
            IsDefault = true
        };

        var service = CreateService();

        // Act
        var act = () => service.IssueCertificateAsync(request);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.CertDefaultMustNotExpire);
        ex.Which.HttpStatus.Should().Be(400);
        _cryptoEngineGrpcServiceMock.Verify(
            c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                It.IsAny<string>(),
                It.IsAny<string>(),
                It.IsAny<string>(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>()),
            Times.Never);
    }

    [Fact]
    public async Task SetDefaultCertificateAsync_WhenNonExpiringActiveCert_ShouldSwapDefaultAndInvalidateCaches()
    {
        // Arrange
        var oldDefaultId = Guid.NewGuid();
        var newDefaultId = Guid.NewGuid();

        var oldDefault = new Certificate(
            oldDefaultId, CurrentUserId, "CN=Old Default", "SN-OLD",
            KeyAlgorithmType.Rsa2048, "PEM", "vault/old",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        var newDefault = new Certificate(
            newDefaultId, CurrentUserId, "CN=New Default", "SN-NEW",
            KeyAlgorithmType.EcdsaP256, "PEM", "vault/new",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: false);

        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(newDefaultId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(newDefault);
        _certificateRepositoryMock.Setup(r => r.FindDefaultActiveByUserIdAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(oldDefault);

        _mapperMock.Setup(m => m.Map<CertificateResponseDto>(newDefault))
            .Returns(new CertificateResponseDto { Id = newDefaultId, IsDefault = true, NeverExpires = true });

        var service = CreateService();

        // Act
        var result = await service.SetDefaultCertificateAsync(newDefaultId);

        // Assert
        oldDefault.IsDefault.Should().BeFalse();
        newDefault.IsDefault.Should().BeTrue();
        result.IsDefault.Should().BeTrue();
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Exactly(2));
        _cacheServiceMock.Verify(c => c.RemoveAsync($"cert:{oldDefaultId}", It.IsAny<CancellationToken>()), Times.Once);
        _cacheServiceMock.Verify(c => c.RemoveAsync($"cert:{newDefaultId}", It.IsAny<CancellationToken>()), Times.Once);
    }

    [Fact]
    public async Task SetDefaultCertificateAsync_WhenExpiringCert_ShouldThrowCertDefaultMustNotExpire()
    {
        // Arrange
        var certId = Guid.NewGuid();
        var expiringCert = new Certificate(
            certId, CurrentUserId, "CN=Expiring", "SN-EXP",
            KeyAlgorithmType.Rsa2048, "PEM", "vault/exp",
            DateTimeOffset.UtcNow.AddDays(30), neverExpires: false);

        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(certId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(expiringCert);

        var service = CreateService();

        // Act
        var act = () => service.SetDefaultCertificateAsync(certId);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.CertDefaultMustNotExpire);
    }

    [Fact]
    public async Task RevokeCertificateAsync_WhenNonAdminRevokesDefaultCert_ShouldThrowCertDefaultCannotRevoke()
    {
        // Arrange
        var certId = Guid.NewGuid();
        var defaultCert = new Certificate(
            certId, CurrentUserId, "CN=Default", "SN-DEF",
            KeyAlgorithmType.Rsa2048, "PEM", "vault/def",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(false);
        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(certId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(defaultCert);

        var service = CreateService();

        // Act
        var act = () => service.RevokeCertificateAsync(certId, new RevokeCertificateRequestDto { Reason = "Direct revoke" });

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.CertDefaultCannotRevoke);
        defaultCert.Status.Should().Be(CertificateStatusType.Active);
    }

    [Fact]
    public async Task RevokeCertificateAsync_WhenAdminRevokesDefaultCert_ShouldRevokeAndPromoteFallback()
    {
        // Arrange
        var defaultId = Guid.NewGuid();
        var fallbackId = Guid.NewGuid();
        var defaultCert = new Certificate(
            defaultId, "usr_victim", "CN=Compromised", "SN-VIC",
            KeyAlgorithmType.Rsa2048, "PEM", "vault/vic",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);
        var fallbackCert = new Certificate(
            fallbackId, "usr_victim", "CN=Backup", "SN-BAK",
            KeyAlgorithmType.Rsa2048, "PEM", "vault/bak",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: false);

        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(defaultId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(defaultCert);
        _certificateRepositoryMock.Setup(r => r.FindLatestActiveNeverExpiringByUserIdAsync("usr_victim", defaultId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(fallbackCert);

        var service = CreateService();

        // Act
        await service.RevokeCertificateAsync(defaultId, new RevokeCertificateRequestDto { Reason = "Account compromised" });

        // Assert
        defaultCert.Status.Should().Be(CertificateStatusType.Revoked);
        defaultCert.IsDefault.Should().BeFalse();
        fallbackCert.IsDefault.Should().BeTrue();
        _cryptoEngineGrpcServiceMock.Verify(c => c.DeleteCertificateKeyPairAsync("vault/vic", CancellationToken.None), Times.Once);
    }

    [Fact]
    public async Task RotateDefaultCertificateAsync_WhenValid_ShouldRevokeOldInsertNewBypassLimitAndPurgeOldVaultKey()
    {
        // Arrange
        var oldId = Guid.NewGuid();
        var oldCert = new Certificate(
            oldId, CurrentUserId, "CN=Default Signer", "SN-OLD",
            KeyAlgorithmType.Rsa2048, "PEM-OLD", "vault/old-key",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        var generatedKeys = new GeneratedKeyMaterialDto
        {
            VaultKeyPath = "vault/new-key",
            PublicKeyPem = "PEM-NEW",
            SerialNumber = "SN-NEW"
        };

        var newCert = new Certificate(
            Guid.NewGuid(), CurrentUserId, "CN=Default Signer", generatedKeys.SerialNumber,
            KeyAlgorithmType.Rsa2048, generatedKeys.PublicKeyPem, generatedKeys.VaultKeyPath,
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(oldId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(oldCert);
        _cryptoEngineGrpcServiceMock
            .Setup(c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                oldCert.SubjectName,
                oldCert.Algorithm.ToString(),
                It.IsAny<DateTimeOffset>(),
                CertificateConsts.NeverExpiresUtc,
                It.IsAny<CancellationToken>()))
            .ReturnsAsync(generatedKeys);
        _certificateManagerMock
            .Setup(m => m.CreateAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                oldCert.SubjectName,
                generatedKeys.SerialNumber,
                oldCert.Algorithm,
                generatedKeys.PublicKeyPem,
                generatedKeys.VaultKeyPath,
                CertificateConsts.NeverExpiresUtc,
                It.IsAny<CancellationToken>(),
                It.IsAny<string?>(),
                It.IsAny<string?>(),
                true,
                true,
                true,
                It.IsAny<SigningAppearance?>()))
            .ReturnsAsync(newCert);
        _mapperMock.Setup(m => m.Map<CertificateResponseDto>(newCert))
            .Returns(new CertificateResponseDto { Id = newCert.Id, IsDefault = true, NeverExpires = true });

        var service = CreateService();

        // Act
        var result = await service.RotateDefaultCertificateAsync(oldId, new RotateCertificateRequestDto
        {
            Reason = "Suspected key compromise"
        });

        // Assert
        oldCert.Status.Should().Be(CertificateStatusType.Revoked);
        oldCert.IsDefault.Should().BeFalse();
        result.RevokedCertificateId.Should().Be(oldId);
        result.NewDefaultCertificate.Id.Should().Be(newCert.Id);
        result.NewDefaultCertificate.IsDefault.Should().BeTrue();
        _certificateRepositoryMock.Verify(r => r.InsertAsync(newCert, It.IsAny<CancellationToken>()), Times.Once);
        _cryptoEngineGrpcServiceMock.Verify(c => c.DeleteCertificateKeyPairAsync("vault/old-key", CancellationToken.None), Times.Once);
        _cacheServiceMock.Verify(c => c.RemoveAsync($"cert:{oldId}", It.IsAny<CancellationToken>()), Times.Once);
    }

    [Fact]
    public async Task RotateDefaultCertificateAsync_WhenDbFails_ShouldCompensateAndPurgeNewVaultKey()
    {
        // Arrange
        var oldId = Guid.NewGuid();
        var oldCert = new Certificate(
            oldId, CurrentUserId, "CN=Default Signer", "SN-OLD",
            KeyAlgorithmType.Rsa2048, "PEM-OLD", "vault/old-key",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        var generatedKeys = new GeneratedKeyMaterialDto
        {
            VaultKeyPath = "vault/new-key",
            PublicKeyPem = "PEM-NEW",
            SerialNumber = "SN-NEW"
        };

        var newCert = new Certificate(
            Guid.NewGuid(), CurrentUserId, "CN=Default Signer", generatedKeys.SerialNumber,
            KeyAlgorithmType.Rsa2048, generatedKeys.PublicKeyPem, generatedKeys.VaultKeyPath,
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(oldId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(oldCert);
        _cryptoEngineGrpcServiceMock
            .Setup(c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                oldCert.SubjectName,
                oldCert.Algorithm.ToString(),
                It.IsAny<DateTimeOffset>(),
                CertificateConsts.NeverExpiresUtc,
                It.IsAny<CancellationToken>()))
            .ReturnsAsync(generatedKeys);
        _certificateManagerMock
            .Setup(m => m.CreateAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                oldCert.SubjectName,
                generatedKeys.SerialNumber,
                oldCert.Algorithm,
                generatedKeys.PublicKeyPem,
                generatedKeys.VaultKeyPath,
                CertificateConsts.NeverExpiresUtc,
                It.IsAny<CancellationToken>(),
                It.IsAny<string?>(),
                It.IsAny<string?>(),
                true,
                true,
                true,
                It.IsAny<SigningAppearance?>()))
            .ReturnsAsync(newCert);
        _unitOfWorkMock
            .Setup(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()))
            .ThrowsAsync(new InvalidOperationException("DB transaction failure"));

        var service = CreateService();

        // Act
        var act = () => service.RotateDefaultCertificateAsync(oldId, new RotateCertificateRequestDto());

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.DatabaseError);
        _cryptoEngineGrpcServiceMock.Verify(c => c.DeleteCertificateKeyPairAsync("vault/new-key", CancellationToken.None), Times.Once);
        _cryptoEngineGrpcServiceMock.Verify(c => c.DeleteCertificateKeyPairAsync("vault/old-key", CancellationToken.None), Times.Never);
    }

    [Fact]
    public async Task EnsureDefaultCertificateAsync_WhenNoneExists_ShouldAutoProvisionNeverExpiringDefault()
    {
        // Arrange
        var generatedKeys = new GeneratedKeyMaterialDto
        {
            VaultKeyPath = "vault/auto-key",
            PublicKeyPem = "PEM-AUTO",
            SerialNumber = "SN-AUTO"
        };

        var autoCert = new Certificate(
            Guid.NewGuid(), CurrentUserId, "CN=alice, O=QuickSign", generatedKeys.SerialNumber,
            KeyAlgorithmType.Rsa2048, generatedKeys.PublicKeyPem, generatedKeys.VaultKeyPath,
            CertificateConsts.NeverExpiresUtc, ownerUserName: "alice", ownerEmail: "alice@example.com",
            neverExpires: true, isDefault: true);

        _certificateRepositoryMock.Setup(r => r.FindDefaultActiveByUserIdAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ReturnsAsync((Certificate?)null);
        _cryptoEngineGrpcServiceMock
            .Setup(c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                "CN=alice, O=QuickSign",
                nameof(KeyAlgorithmType.Rsa2048),
                It.IsAny<DateTimeOffset>(),
                CertificateConsts.NeverExpiresUtc,
                It.IsAny<CancellationToken>()))
            .ReturnsAsync(generatedKeys);
        _certificateManagerMock
            .Setup(m => m.CreateAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                "CN=alice, O=QuickSign",
                generatedKeys.SerialNumber,
                KeyAlgorithmType.Rsa2048,
                generatedKeys.PublicKeyPem,
                generatedKeys.VaultKeyPath,
                CertificateConsts.NeverExpiresUtc,
                It.IsAny<CancellationToken>(),
                "alice",
                "alice@example.com",
                true,
                true,
                true,
                It.IsAny<SigningAppearance?>()))
            .ReturnsAsync(autoCert);
        _mapperMock.Setup(m => m.Map<CertificateResponseDto>(autoCert))
            .Returns(new CertificateResponseDto { Id = autoCert.Id, IsDefault = true, NeverExpires = true });

        var service = CreateService();

        // Act
        var result = await service.EnsureDefaultCertificateAsync(CurrentUserId, "alice", "alice@example.com");

        // Assert
        result.Should().NotBeNull();
        result!.IsDefault.Should().BeTrue();
        result.NeverExpires.Should().BeTrue();
        _certificateRepositoryMock.Verify(r => r.InsertAsync(autoCert, It.IsAny<CancellationToken>()), Times.Once);
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Once);
    }

    [Fact]
    public async Task UpdateAppearanceAsync_WhenOwnerUpdatesActiveCert_ShouldPersistAndInvalidateCache()
    {
        // Arrange
        var certId = Guid.NewGuid();
        var cert = new Certificate(
            certId, CurrentUserId, "CN=My Cert", "SN-UPD-01",
            KeyAlgorithmType.Rsa2048, "PEM", "vault/upd-1",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(certId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(cert);

        var dto = new SigningAppearanceDto
        {
            PaperSize = PaperSizeType.A4Landscape,
            Mode = SigningAppearanceMode.Margin,
            Margin = new MarginPlacementDto
            {
                Edge = MarginEdgeType.Top,
                OffsetPt = 18,
                PageScope = SigningPageScopeType.AllPages,
                ShowQr = true
            },
            IncludeVerifyLink = true
        };

        _mapperMock.Setup(m => m.Map<CertificateResponseDto>(cert))
            .Returns(new CertificateResponseDto { Id = certId, SigningAppearance = dto });

        var service = CreateService();

        // Act
        var result = await service.UpdateAppearanceAsync(certId, new UpdateCertificateAppearanceRequestDto
        {
            SigningAppearance = dto
        });

        // Assert
        cert.SigningAppearance.Mode.Should().Be(SigningAppearanceMode.Margin);
        cert.SigningAppearance.PaperSize.Should().Be(PaperSizeType.A4Landscape);
        cert.SigningAppearance.Margin.Edge.Should().Be(MarginEdgeType.Top);
        result.SigningAppearance.Mode.Should().Be(SigningAppearanceMode.Margin);
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Once);
        _cacheServiceMock.Verify(c => c.RemoveAsync($"cert:{certId}", It.IsAny<CancellationToken>()), Times.Once);
    }

    [Fact]
    public async Task UpdateAppearanceAsync_WhenOtherUserAttemptsUpdate_ShouldThrowForbidden403()
    {
        // Arrange
        var certId = Guid.NewGuid();
        var cert = new Certificate(
            certId, "usr_OTHER", "CN=Other Cert", "SN-OTH-01",
            KeyAlgorithmType.Rsa2048, "PEM", "vault/oth-1",
            CertificateConsts.NeverExpiresUtc, neverExpires: true, isDefault: true);

        _certificateRepositoryMock.Setup(r => r.GetByIdAsync(certId, It.IsAny<CancellationToken>()))
            .ReturnsAsync(cert);

        var service = CreateService();

        // Act
        var act = () => service.UpdateAppearanceAsync(certId, new UpdateCertificateAppearanceRequestDto
        {
            SigningAppearance = new SigningAppearanceDto()
        });

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.UnauthorizedCertificateAccess);
        ex.Which.HttpStatus.Should().Be(403);
        _unitOfWorkMock.Verify(u => u.SaveChangesAsync(It.IsAny<CancellationToken>()), Times.Never);
    }

    [Fact]
    public async Task IssueCertificateAsync_WhenQuotaReachedInPreCheck_ShouldThrowWithoutCallingVaultGrpc()
    {
        // Arrange
        var request = new IssueCertificateRequestDto
        {
            SubjectName = "CN=Quota Exceeded User",
            Algorithm = KeyAlgorithmType.Rsa2048,
            ValidityDays = 365
        };

        _certificateManagerMock
            .Setup(m => m.EnsureActiveLimitAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .ThrowsAsync(new BusinessException(
                QuickSignDomainErrorCodes.MaxActiveCertsReached,
                "Maximum limit of 5 active certificates per user has been reached.",
                400));

        var service = CreateService();

        // Act
        var act = () => service.IssueCertificateAsync(request);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.MaxActiveCertsReached);
        ex.Which.HttpStatus.Should().Be(400);

        _cryptoEngineGrpcServiceMock.Verify(
            c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                It.IsAny<string>(),
                It.IsAny<string>(),
                It.IsAny<string>(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>()),
            Times.Never);

        _cryptoEngineGrpcServiceMock.Verify(
            c => c.DeleteCertificateKeyPairAsync(It.IsAny<string>(), It.IsAny<CancellationToken>()),
            Times.Never);
    }

    [Fact]
    public async Task IssueCertificateAsync_WhenConcurrentRaceExceedsQuotaAfterGrpc_ShouldPurgeVaultKey()
    {
        // Arrange
        var request = new IssueCertificateRequestDto
        {
            SubjectName = "CN=Concurrent Race User",
            Algorithm = KeyAlgorithmType.EcdsaP256,
            ValidityDays = 365
        };

        const string vaultPath = "secret/data/users/usr_01HXYZ987654321/keys/cert-race";
        _cryptoEngineGrpcServiceMock
            .Setup(c => c.GenerateCertificateKeyPairAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                request.SubjectName,
                request.Algorithm.ToString(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>()))
            .ReturnsAsync(new GeneratedKeyMaterialDto
            {
                VaultKeyPath = vaultPath,
                PublicKeyPem = "-----BEGIN PUBLIC KEY-----\nRACE\n-----END PUBLIC KEY-----",
                SerialNumber = "RACE001"
            });

        _certificateManagerMock
            .Setup(m => m.EnsureActiveLimitAsync(CurrentUserId, It.IsAny<CancellationToken>()))
            .Returns(Task.CompletedTask);

        _certificateManagerMock
            .Setup(m => m.CreateAsync(
                It.IsAny<Guid>(),
                CurrentUserId,
                request.SubjectName,
                "RACE001",
                request.Algorithm,
                It.IsAny<string>(),
                vaultPath,
                It.IsAny<DateTimeOffset>(),
                It.IsAny<CancellationToken>(),
                It.IsAny<string?>(),
                It.IsAny<string?>(),
                It.IsAny<bool>(),
                It.IsAny<bool>(),
                It.IsAny<bool>(),
                It.IsAny<SigningAppearance?>()))
            .ThrowsAsync(new BusinessException(
                QuickSignDomainErrorCodes.MaxActiveCertsReached,
                "Maximum limit of 5 active certificates per user has been reached.",
                400));

        var service = CreateService();

        // Act
        var act = () => service.IssueCertificateAsync(request);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.MaxActiveCertsReached);

        _cryptoEngineGrpcServiceMock.Verify(
            c => c.DeleteCertificateKeyPairAsync(vaultPath, It.IsAny<CancellationToken>()),
            Times.Once);
    }

    [Fact]
    public void AutoMapper_WhenActiveCertificatePastExpiresAt_ShouldMapEffectiveStatusAsExpired()
    {
        // Arrange
        var mapperConfig = new MapperConfiguration(cfg => cfg.AddProfile<QuickSignApplicationAutoMapperProfile>());
        var mapper = mapperConfig.CreateMapper();

        var expiredCert = new Certificate(
            Guid.NewGuid(),
            CurrentUserId,
            "CN=Expired Cert",
            "SN-EXP-01",
            KeyAlgorithmType.Rsa2048,
            "PEM",
            "vault/exp-1",
            DateTimeOffset.UtcNow.AddMinutes(-5),
            neverExpires: false);

        var nonExpiringCert = new Certificate(
            Guid.NewGuid(),
            CurrentUserId,
            "CN=Non Expiring Cert",
            "SN-NONEXP-01",
            KeyAlgorithmType.Rsa2048,
            "PEM",
            "vault/nonexp-1",
            CertificateConsts.NeverExpiresUtc,
            neverExpires: true);

        // Act
        var expiredDto = mapper.Map<CertificateResponseDto>(expiredCert);
        var activeDto = mapper.Map<CertificateResponseDto>(nonExpiringCert);

        // Assert
        expiredDto.Status.Should().Be(CertificateStatusType.Expired);
        activeDto.Status.Should().Be(CertificateStatusType.Active);
    }
}
