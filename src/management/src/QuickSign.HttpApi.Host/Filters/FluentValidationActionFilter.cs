using System.Diagnostics;
using FluentValidation;
using Microsoft.AspNetCore.Mvc;
using Microsoft.AspNetCore.Mvc.Filters;
using QuickSign.Domain.Shared;

namespace QuickSign.HttpApi.Host.Filters;

/// <summary>
/// Automatically executes registered FluentValidation validators for controller action arguments
/// and returns a standardized 400 INVALID_PAYLOAD response per ADR 0001.
/// </summary>
public sealed class FluentValidationActionFilter : IAsyncActionFilter
{
    private readonly IServiceProvider _serviceProvider;

    public FluentValidationActionFilter(IServiceProvider serviceProvider)
    {
        _serviceProvider = serviceProvider;
    }

    public async Task OnActionExecutionAsync(ActionExecutingContext context, ActionExecutionDelegate next)
    {
        var errors = new Dictionary<string, string[]>(StringComparer.OrdinalIgnoreCase);

        foreach (var argument in context.ActionArguments.Values)
        {
            if (argument is null)
            {
                continue;
            }

            var validatorType = typeof(IValidator<>).MakeGenericType(argument.GetType());
            if (_serviceProvider.GetService(validatorType) is not IValidator validator)
            {
                continue;
            }

            var validationContext = new ValidationContext<object>(argument);
            var result = await validator.ValidateAsync(validationContext, context.HttpContext.RequestAborted);
            if (result.IsValid)
            {
                continue;
            }

            foreach (var group in result.Errors.GroupBy(e => e.PropertyName))
            {
                var key = string.IsNullOrWhiteSpace(group.Key)
                    ? "request"
                    : char.ToLowerInvariant(group.Key[0]) + group.Key[1..];
                errors[key] = group.Select(e => e.ErrorMessage).Distinct().ToArray();
            }
        }

        if (errors.Count > 0)
        {
            var traceId = Activity.Current?.Id ?? context.HttpContext.TraceIdentifier;
            var payload = new Dictionary<string, object?>
            {
                ["errorCode"] = QuickSignDomainErrorCodes.InvalidPayload,
                ["httpStatus"] = StatusCodes.Status400BadRequest,
                ["timestamp"] = DateTimeOffset.UtcNow.ToString("O"),
                ["traceId"] = traceId,
                ["details"] = errors
            };

            context.Result = new BadRequestObjectResult(payload);
            return;
        }

        await next();
    }
}
