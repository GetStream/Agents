using System.Globalization;
using Microsoft.Extensions.Logging;

namespace GetStream.VisionAgents;

/// <summary>
/// What a client logs when nothing else is given: one line per entry on standard error, so a
/// plain console app sees its worker start without setting up any logging.
/// </summary>
internal sealed class StandardErrorLogger : ILogger
{
    public const string Prefix = "[stream-agents] ";

    public static readonly StandardErrorLogger Instance = new(() => Console.Error);

    private readonly Func<TextWriter> _writer;

    internal StandardErrorLogger(Func<TextWriter> writer) => _writer = writer;

    public IDisposable? BeginScope<TState>(TState state) where TState : notnull => null;

    public bool IsEnabled(LogLevel logLevel) => logLevel is >= LogLevel.Information and < LogLevel.None;

    // The exception's message is already in the line; a stack trace is the app's own logger's to print.
    public void Log<TState>(LogLevel logLevel, EventId eventId, TState state, Exception? exception, Func<TState, Exception?, string> formatter)
    {
        if (IsEnabled(logLevel))
        {
            _writer().WriteLine(Prefix + formatter(state, exception));
        }
    }
}

/// <summary>The lines a dispatch worker logs.</summary>
internal static class DispatchLog
{
    public static readonly Action<ILogger, string, Exception?> Started = LoggerMessage.Define<string>(
        LogLevel.Information, new EventId(1, "DispatchStarted"), "running tool dispatch for tools: [{Tools}]");

    public static readonly Action<ILogger, string, string, Exception?> ToolFailed = LoggerMessage.Define<string, string>(
        LogLevel.Warning, new EventId(2, "ToolFailed"), "tool {Tool} failed: {Message}");

    public static readonly Action<ILogger, string, Exception?> UnknownTool = LoggerMessage.Define<string>(
        LogLevel.Warning, new EventId(3, "UnknownTool"), "the router sent a call of {Tool}, which this worker does not run");

    public static readonly Action<ILogger, string, string, string, string, string, Exception?> ToolCalls =
        LoggerMessage.Define<string, string, string, string, string>(
            LogLevel.Information, new EventId(4, "ToolCalls"),
            "so far handled {ToolCalls}: {Average} average, {P99} p99, {SuccessRate}% success rate, {Errors}");
}

/// <summary>How the hosted calls answered so far went, for the log.</summary>
internal sealed class ToolCallStats
{
    /// <summary>How many of the latest calls the p99 is read from, so a worker up for weeks holds no more.</summary>
    public const int TimingsKept = 1000;

    private readonly Lock _lock = new();
    private readonly List<double> _recentMs = [];
    private int _oldest;
    private long _handled;
    private long _errors;
    private double _totalMs;
    // _handled when the last summary was written, so a quiet worker repeats nothing.
    private long _summarized;

    public void Add(TimeSpan took, bool failed)
    {
        var ms = took.TotalMilliseconds;
        lock (_lock)
        {
            _handled++;
            _totalMs += ms;
            if (failed)
            {
                _errors++;
            }
            if (_recentMs.Count < TimingsKept)
            {
                _recentMs.Add(ms);
            }
            else
            {
                _recentMs[_oldest] = ms;
                _oldest = (_oldest + 1) % TimingsKept;
            }
        }
    }

    /// <summary>Logs every call so far, unless none arrived since the last time.</summary>
    public void Log(ILogger logger)
    {
        string calls, average, p99, success, errors;
        lock (_lock)
        {
            if (_handled == _summarized)
            {
                return;
            }
            _summarized = _handled;
            var sorted = _recentMs.Order().ToArray();
            calls = Counted(_handled, "tool call");
            average = Duration(_totalMs / _handled);
            p99 = Duration(sorted[(int)Math.Ceiling(sorted.Length * 0.99) - 1]);
            // Rounded down, so a worker with one failure in a thousand never reads 100%.
            success = (Math.Floor((double)(_handled - _errors) / _handled * 1000) / 10).ToString(CultureInfo.InvariantCulture);
            errors = Counted(_errors, "error");
        }
        DispatchLog.ToolCalls(logger, calls, average, p99, success, errors, null);
    }

    internal static string Counted(long count, string noun) =>
        $"{count.ToString(CultureInfo.InvariantCulture)} {noun}{(count == 1 ? "" : "s")}";

    internal static string Duration(double ms) => ms switch
    {
        >= 1000 => (ms / 1000).ToString("0.0", CultureInfo.InvariantCulture) + " s",
        < 10 => ms.ToString("0.0", CultureInfo.InvariantCulture) + " ms",
        _ => Math.Round(ms, MidpointRounding.AwayFromZero).ToString("0", CultureInfo.InvariantCulture) + " ms",
    };
}
