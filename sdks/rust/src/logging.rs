use std::fmt;
use std::sync::Arc;

/// How much a log line matters.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Level {
    Info,
    Warn,
}

/// Where a client's log lines go: what its workers do, such as the tools
/// [`run_dispatch`](crate::Client::run_dispatch) runs and how their calls went.
///
/// On by default, to standard error, so a worker says what it runs without the app setting
/// anything up. Every line starts `[stream-agents] `. An app with a logger of its own, such as
/// `tracing` or `log`, routes the lines there with [`Logging::custom`]:
///
/// ```
/// use vision_agents::{Level, Logging};
///
/// let logging = Logging::custom(|level, line| match level {
///     Level::Info => println!("info: {line}"),
///     Level::Warn => println!("warn: {line}"),
/// });
/// ```
#[derive(Clone, Default)]
pub enum Logging {
    /// Each line on standard error.
    #[default]
    Stderr,
    /// Nothing.
    Off,
    /// Each line handed to a function of the app's.
    #[allow(clippy::type_complexity)]
    Custom(Arc<dyn Fn(Level, &str) + Send + Sync>),
}

impl Logging {
    /// Lines handed to `log`, for an app that sends them on to its own logger.
    pub fn custom(log: impl Fn(Level, &str) + Send + Sync + 'static) -> Self {
        Logging::Custom(Arc::new(log))
    }

    /// Writes one line, prefixed so it can be told apart from the app's own.
    pub(crate) fn log(&self, level: Level, line: &str) {
        match self {
            Logging::Off => {}
            Logging::Stderr => eprintln!("[stream-agents] {line}"),
            Logging::Custom(log) => log(level, &format!("[stream-agents] {line}")),
        }
    }
}

impl fmt::Debug for Logging {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(match self {
            Logging::Stderr => "Stderr",
            Logging::Off => "Off",
            Logging::Custom(_) => "Custom(..)",
        })
    }
}
