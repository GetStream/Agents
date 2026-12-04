using System.Collections.Concurrent;
using System.Text.Json.Nodes;
using Microsoft.Extensions.Logging;
using Microsoft.Extensions.Logging.Abstractions;

namespace GetStream.VisionAgents.Tests;

public sealed class DispatchLoggingTests
{
    private const string Summary = @"[\d.]+ m?s average, [\d.]+ m?s p99";

    [Fact]
    public async Task AWorkerLogsTheToolsItRunsAToolThatFailsAToolItDoesNotRunAndHowItsCallsWent()
    {
        await using var router = await TestRouter.StartAsync();
        router.OnSocket("/v1/dispatch", async peer =>
        {
            await peer.SendAsync(new { type = "ready", worker_id = "worker-1" });
            await peer.ReceiveAsync("host_tools");
            await peer.SendAsync(new { type = "tool_call", id = "call-1", session_id = "s", name = "lookup", arguments = "{}" });
            await peer.ReceiveAsync("tool_result");
            await peer.SendAsync(new { type = "tool_call", id = "call-2", session_id = "s", name = "broken", arguments = "{}" });
            await peer.ReceiveAsync("tool_result");
            await peer.SendAsync(new { type = "tool_call", id = "call-3", session_id = "s", name = "delete_everything", arguments = "{}" });
            await peer.ReceiveAsync("tool_result");
        });
        var logger = new CapturingLogger();
        using var client = Fixtures.Client(router, logger);
        Register(client);
        var dispatch = new Dispatch(new DispatchOptions { Client = client, LogEvery = Timeout.InfiniteTimeSpan }).Host(client);

        await dispatch.RunAsync(TestContext.Current.CancellationToken).WaitAsync(TestRouter.Patience, TestContext.Current.CancellationToken);

        var lines = logger.Lines;
        Assert.Equal(4, lines.Count);
        Assert.Equal((LogLevel.Information, "running tool dispatch for tools: [lookup, broken]"), (lines[0].Level, lines[0].Message));
        Assert.Equal((LogLevel.Warning, "tool broken failed: no such order"), (lines[1].Level, lines[1].Message));
        Assert.Equal("no such order", Assert.IsType<InvalidOperationException>(lines[1].Exception).Message);
        Assert.Equal((LogLevel.Warning, "the router sent a call of delete_everything, which this worker does not run"),
            (lines[2].Level, lines[2].Message));
        // The call of a tool this worker does not run is not one of the calls it handled.
        Assert.Equal(LogLevel.Information, lines[3].Level);
        Assert.Matches($"^so far handled 2 tool calls: {Summary}, 50% success rate, 1 error$", lines[3].Message);
    }

    [Fact]
    public async Task AQuietWorkerDoesNotRepeatItsSummary()
    {
        await using var router = await TestRouter.StartAsync();
        var logger = new CapturingLogger();
        router.OnSocket("/v1/dispatch", async peer =>
        {
            await peer.SendAsync(new { type = "ready", worker_id = "worker-1" });
            await peer.ReceiveAsync("host_tools");
            await peer.SendAsync(new { type = "tool_call", id = "call-1", session_id = "s", name = "lookup", arguments = "{}" });
            await peer.ReceiveAsync("tool_result");
            // Summed up on the timer, then a few more turns of it with nothing new.
            await Task.Run(async () =>
            {
                while (!logger.Lines.Any(line => line.Message.StartsWith("so far", StringComparison.Ordinal)))
                {
                    await Task.Delay(10);
                }
            }).WaitAsync(TestRouter.Patience);
            await Task.Delay(150);
        });
        using var client = Fixtures.Client(router, logger);
        Register(client);
        var dispatch = new Dispatch(new DispatchOptions { Client = client, LogEvery = TimeSpan.FromMilliseconds(20) }).Host(client);

        await dispatch.RunAsync(TestContext.Current.CancellationToken).WaitAsync(TestRouter.Patience, TestContext.Current.CancellationToken);

        var summary = Assert.Single(logger.Lines, line => line.Message.StartsWith("so far", StringComparison.Ordinal));
        Assert.Matches($"^so far handled 1 tool call: {Summary}, 100% success rate, 0 errors$", summary.Message);
    }

    [Fact]
    public async Task AClientWhoseLoggingIsOffLogsNothing()
    {
        await using var router = await TestRouter.StartAsync();
        router.OnSocket("/v1/dispatch", async peer =>
        {
            await peer.SendAsync(new { type = "ready", worker_id = "worker-1" });
            await peer.ReceiveAsync("host_tools");
            await peer.SendAsync(new { type = "tool_call", id = "call-1", session_id = "s", name = "lookup", arguments = "{}" });
            await peer.ReceiveAsync("tool_result");
            await peer.SendAsync(new { type = "tool_call", id = "call-2", session_id = "s", name = "broken", arguments = "{}" });
            await peer.ReceiveAsync("tool_result");
            await peer.SendAsync(new { type = "tool_call", id = "call-3", session_id = "s", name = "delete_everything", arguments = "{}" });
            await peer.ReceiveAsync("tool_result");
        });
        var logger = new CapturingLogger();
        using var client = Fixtures.Client(router, logger);
        client.Logger = NullLogger.Instance;
        Register(client);

        await client.RunDispatchAsync(TestContext.Current.CancellationToken).WaitAsync(TestRouter.Patience, TestContext.Current.CancellationToken);

        Assert.Empty(logger.Lines);
    }

    [Fact]
    public void AClientLogsToStandardErrorUnlessToldOtherwise()
    {
        using var plain = new VisionAgentsClient(new VisionAgentsOptions { Url = "http://x", CustomerId = "examples" });
        var logger = new CapturingLogger();
        using var told = new VisionAgentsClient(new VisionAgentsOptions { Url = "http://x", CustomerId = "examples", Logger = logger });

        using var user = told.AsUser("ada", "token");

        Assert.Same(StandardErrorLogger.Instance, plain.Logger);
        Assert.Same(logger, told.Logger);
        Assert.Same(logger, user.Logger);
        Assert.Throws<ArgumentNullException>(() => { plain.Logger = null!; });
    }

    [Fact]
    public void TheStandardErrorLoggerWritesOneLinePerEntryFromInformationUp()
    {
        using var written = new StringWriter();
        var logger = new StandardErrorLogger(() => written);

        DispatchLog.Started(logger, "weather_lookup, other", null);
        logger.LogDebug("not this");
        DispatchLog.ToolFailed(logger, "other", "boom", new InvalidOperationException("boom"));

        Assert.Equal(
            "[stream-agents] running tool dispatch for tools: [weather_lookup, other]" + Environment.NewLine
            + "[stream-agents] tool other failed: boom" + Environment.NewLine,
            written.ToString());
    }

    [Fact]
    public void ASummaryReadsTheAverageOfEveryCallAndTheP99OfTheLatest()
    {
        var stats = new ToolCallStats();
        var logger = new CapturingLogger();
        stats.Add(TimeSpan.FromMilliseconds(186), failed: true);
        for (var i = 0; i < 9; i++)
        {
            stats.Add(TimeSpan.FromMilliseconds(26), failed: false);
        }

        stats.Log(logger);
        stats.Log(logger);

        var line = Assert.Single(logger.Lines);
        Assert.Equal((LogLevel.Information, "so far handled 10 tool calls: 42 ms average, 186 ms p99, 90% success rate, 1 error"),
            (line.Level, line.Message));
    }

    [Fact]
    public void TheP99ForgetsTheOldestCallsAndTheSuccessRateIsRoundedDown()
    {
        var stats = new ToolCallStats();
        var logger = new CapturingLogger();
        stats.Add(TimeSpan.FromMilliseconds(5000), failed: true);
        for (var i = 0; i < ToolCallStats.TimingsKept; i++)
        {
            stats.Add(TimeSpan.FromMilliseconds(1), failed: false);
        }

        stats.Log(logger);

        Assert.Equal("so far handled 1001 tool calls: 6.0 ms average, 1.0 ms p99, 99.9% success rate, 1 error", Assert.Single(logger.Lines).Message);
    }

    [Theory]
    [InlineData(3.44, "3.4 ms")]
    [InlineData(42.4, "42 ms")]
    [InlineData(999.4, "999 ms")]
    [InlineData(1000, "1.0 s")]
    [InlineData(1234, "1.2 s")]
    public void ADurationIsWrittenToTheDigitsThatMatter(double ms, string written)
    {
        Assert.Equal(written, ToolCallStats.Duration(ms));
    }

    private static void Register(VisionAgentsClient client)
    {
        client.Tools.Register("lookup", "Look up", new JsonObject(), (_, _) => Task.FromResult<object?>("found"));
        client.Tools.Register("broken", "Fail", new JsonObject(), (_, _) => throw new InvalidOperationException("no such order"));
    }

    private sealed record Line(LogLevel Level, string Message, Exception? Exception);

    private sealed class CapturingLogger : ILogger
    {
        private readonly ConcurrentQueue<Line> _lines = new();

        public IReadOnlyList<Line> Lines => [.. _lines];

        public IDisposable? BeginScope<TState>(TState state) where TState : notnull => null;

        public bool IsEnabled(LogLevel logLevel) => true;

        public void Log<TState>(LogLevel logLevel, EventId eventId, TState state, Exception? exception, Func<TState, Exception?, string> formatter) =>
            _lines.Enqueue(new Line(logLevel, formatter(state, exception), exception));
    }
}
