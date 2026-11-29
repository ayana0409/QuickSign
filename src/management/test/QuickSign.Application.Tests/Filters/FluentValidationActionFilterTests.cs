using FluentAssertions;
using FluentValidation;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Mvc;
using Microsoft.AspNetCore.Mvc.Abstractions;
using Microsoft.AspNetCore.Mvc.Filters;
using Microsoft.AspNetCore.Routing;
using Microsoft.Extensions.DependencyInjection;
using QuickSign.Application.Contracts.DTOs.ApiKeys;
using QuickSign.Application.Validators;
using QuickSign.Domain.Shared;
using QuickSign.HttpApi.Host.Filters;
using Xunit;

namespace QuickSign.Application.Tests.Filters;

public class FluentValidationActionFilterTests
{
    [Fact]
    public async Task OnActionExecutionAsync_WhenDtoInvalid_ShouldShortCircuitWith400InvalidPayload()
    {
        // Arrange
        var services = new ServiceCollection();
        services.AddScoped<IValidator<CreateApiKeyRequestDto>, CreateApiKeyRequestValidator>();
        using var provider = services.BuildServiceProvider();

        var filter = new FluentValidationActionFilter(provider);
        var actionContext = new ActionContext(new DefaultHttpContext(), new RouteData(), new ActionDescriptor());
        var executingContext = new ActionExecutingContext(
            actionContext,
            new List<IFilterMetadata>(),
            new Dictionary<string, object?>
            {
                ["request"] = new CreateApiKeyRequestDto
                {
                    Name = "",
                    Scopes = "admin,invalid"
                }
            },
            controller: new object());

        var nextCalled = false;

        // Act
        await filter.OnActionExecutionAsync(executingContext, () =>
        {
            nextCalled = true;
            return Task.FromResult(new ActionExecutedContext(actionContext, new List<IFilterMetadata>(), new object()));
        });

        // Assert
        nextCalled.Should().BeFalse();
        var badRequest = executingContext.Result.Should().BeOfType<BadRequestObjectResult>().Subject;
        var payload = badRequest.Value.Should().BeOfType<Dictionary<string, object?>>().Subject;
        payload["errorCode"].Should().Be(QuickSignDomainErrorCodes.InvalidPayload);
        payload["httpStatus"].Should().Be(400);
        payload["details"].Should().NotBeNull();
    }
}
