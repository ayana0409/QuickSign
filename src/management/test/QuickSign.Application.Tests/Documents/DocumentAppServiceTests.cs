using AutoMapper;
using FluentAssertions;
using Moq;
using QuickSign.Application.Contracts.DTOs.Documents;
using QuickSign.Application.Contracts.Infrastructure;
using QuickSign.Application.Mappings;
using QuickSign.Application.Services;
using QuickSign.Domain.Documents;
using QuickSign.Domain.Exceptions;
using QuickSign.Domain.Repositories;
using QuickSign.Domain.Shared;
using QuickSign.Domain.Shared.Documents;
using Xunit;

namespace QuickSign.Application.Tests.Documents;

public class DocumentAppServiceTests
{
    private readonly Mock<ISignedDocumentRepository> _signedDocumentRepositoryMock = new();
    private readonly Mock<ICurrentUserService> _currentUserServiceMock = new();
    private readonly IMapper _mapper;

    public DocumentAppServiceTests()
    {
        var mapperConfig = new MapperConfiguration(cfg => cfg.AddProfile<QuickSignApplicationAutoMapperProfile>());
        _mapper = mapperConfig.CreateMapper();
    }

    private DocumentAppService CreateService()
    {
        return new DocumentAppService(
            _signedDocumentRepositoryMock.Object,
            _currentUserServiceMock.Object,
            _mapper);
    }

    private static SignedDocument CreateSampleDocument(string ownerUserId = "usr-owner-01")
    {
        var doc = new SignedDocument(
            id: Guid.NewGuid(),
            documentCode: new DocumentCode("DOC-2026-PUB00001"),
            userId: ownerUserId,
            certificateId: Guid.NewGuid(),
            apiKeyId: Guid.NewGuid(),
            docType: DocumentType.Pdf,
            documentName: "Contract_2026.pdf",
            originalHash: new Sha256Hash(new string('a', 64)),
            signedHash: new Sha256Hash(new string('b', 64)),
            signatureValue: "BASE64_SIGNATURE_BLOB",
            storagePath: "quicksign/signed/usr-owner-01/DOC-2026-PUB00001.pdf");

        doc.IncrementMetrics(isUnique: true, isTampered: false, timestamp: DateTimeOffset.UtcNow);
        doc.IncrementMetrics(isUnique: false, isTampered: false, timestamp: DateTimeOffset.UtcNow);
        return doc;
    }

    [Fact]
    public async Task GetByCodeAsync_ShouldReturnSanitizedPublicDtoWithoutInternalMetadata()
    {
        // Arrange
        var doc = CreateSampleDocument();
        _signedDocumentRepositoryMock
            .Setup(r => r.GetByCodeAsync("DOC-2026-PUB00001", It.IsAny<CancellationToken>()))
            .ReturnsAsync(doc);

        var service = CreateService();

        // Act
        var result = await service.GetByCodeAsync("DOC-2026-PUB00001");

        // Assert
        result.Should().BeOfType<PublicDocumentLookupDto>();
        result.DocumentCode.Should().Be("DOC-2026-PUB00001");
        result.DocumentName.Should().Be("Contract_2026.pdf");
        result.DocType.Should().Be(DocumentType.Pdf);
        result.TotalVerifyCount.Should().Be(2);
        result.CreatedAt.Should().Be(doc.CreatedAt);

        // Verify PublicDocumentLookupDto exposes only the 5 safe public properties
        typeof(PublicDocumentLookupDto).GetProperties().Select(p => p.Name).Should().BeEquivalentTo(
            nameof(PublicDocumentLookupDto.DocumentCode),
            nameof(PublicDocumentLookupDto.DocumentName),
            nameof(PublicDocumentLookupDto.DocType),
            nameof(PublicDocumentLookupDto.CreatedAt),
            nameof(PublicDocumentLookupDto.TotalVerifyCount));
    }

    [Fact]
    public async Task GetByIdAsync_WhenAdminRoleVariant_ShouldAllowViewingOtherUsersDocument()
    {
        // Arrange
        var doc = CreateSampleDocument(ownerUserId: "usr-owner-01");
        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns("usr-sso-admin");
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(true);
        _signedDocumentRepositoryMock
            .Setup(r => r.GetByIdAsync(doc.Id, It.IsAny<CancellationToken>()))
            .ReturnsAsync(doc);

        var service = CreateService();

        // Act
        var result = await service.GetByIdAsync(doc.Id);

        // Assert
        result.Id.Should().Be(doc.Id);
        result.UserId.Should().Be("usr-owner-01");
    }

    [Fact]
    public async Task GetVerificationHistoryAsync_WhenOtherNonAdminUser_ShouldThrowForbidden403()
    {
        // Arrange
        var doc = CreateSampleDocument(ownerUserId: "usr-owner-01");
        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns("usr-intruder");
        _currentUserServiceMock.Setup(s => s.IsAdmin).Returns(false);
        _signedDocumentRepositoryMock
            .Setup(r => r.GetByIdAsync(doc.Id, It.IsAny<CancellationToken>()))
            .ReturnsAsync(doc);

        var service = CreateService();

        // Act
        var act = () => service.GetVerificationHistoryAsync(doc.Id);

        // Assert
        var ex = await act.Should().ThrowAsync<BusinessException>();
        ex.Which.ErrorCode.Should().Be(QuickSignDomainErrorCodes.ForbiddenAccess);
        ex.Which.HttpStatus.Should().Be(403);
    }

    [Fact]
    public async Task PaginationMethods_ShouldClampNegativeSkipAndExcessiveMaxResultCount()
    {
        // Arrange
        var doc = CreateSampleDocument(ownerUserId: "usr-owner-01");
        _currentUserServiceMock.Setup(s => s.GetRequiredUserId()).Returns("usr-owner-01");

        _signedDocumentRepositoryMock
            .Setup(r => r.GetListByUserIdAsync("usr-owner-01", 0, 100, It.IsAny<CancellationToken>()))
            .ReturnsAsync(Array.Empty<SignedDocument>());

        _signedDocumentRepositoryMock
            .Setup(r => r.GetByIdAsync(doc.Id, It.IsAny<CancellationToken>()))
            .ReturnsAsync(doc);

        _signedDocumentRepositoryMock
            .Setup(r => r.GetVerificationLogsAsync(doc.Id, 0, 1, It.IsAny<CancellationToken>()))
            .ReturnsAsync(Array.Empty<VerificationLog>());

        var service = CreateService();

        // Act
        await service.GetMyDocumentsAsync(skipCount: -10, maxResultCount: 5000);
        await service.GetVerificationHistoryAsync(doc.Id, skipCount: -1, maxResultCount: 0);

        // Assert
        _signedDocumentRepositoryMock.Verify(
            r => r.GetListByUserIdAsync("usr-owner-01", 0, 100, It.IsAny<CancellationToken>()),
            Times.Once);
        _signedDocumentRepositoryMock.Verify(
            r => r.GetVerificationLogsAsync(doc.Id, 0, 1, It.IsAny<CancellationToken>()),
            Times.Once);
    }
}
