use std::collections::{BTreeMap, HashMap, VecDeque};
use std::future::Future;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex as SyncMutex, PoisonError};
use std::time::Duration;

use futures_util::FutureExt;
use futures_util::future::BoxFuture;
use serde_json::{Value, json};
use tokio::sync::Mutex;
use tokio::task::{AbortHandle, JoinSet};
use tokio::time::Instant;
use tokio_util::sync::CancellationToken;

use crate::agent::Agent;
use crate::client::Client;
use crate::error::{Error, Result};
use crate::logging::Level;
use crate::responses::{AgentResponse, Responses};
use crate::session::Session;
use crate::socket::{Frame, Incoming, SocketSender};
use crate::tool_call::{Holds, Line, ToolCallContext, to_run};
use crate::tools::Tools;
use crate::types;

/// How many calls a worker takes at once when it does not say.
const DEFAULT_CAPACITY: u32 = 4;

/// How often the worker tells the router how it is doing.
const REPORT_EVERY: Duration = Duration::from_secs(15);

/// How often the worker logs how its hosted calls went, when it does not say.
const DEFAULT_LOG_EVERY: Duration = Duration::from_secs(60);

/// How many of the latest hosted calls' durations the p99 is taken over.
const TIMINGS_KEPT: usize = 1000;

/// A call that arrived, as the router hands it to a worker.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct InboundCall {
    /// The Stream call the caller is already in, which is the one to join.
    pub call_id: String,
    pub call_type: String,
    /// The session to open for the call, with voice: the call is named for it. Empty for a
    /// number attached before calls were, which has to be attached again.
    pub session_id: String,
    /// The number they rang, which is what the agent acts from and can transfer on.
    pub called_number: String,
    /// The number they rang from, where the vendor passed it on.
    pub caller_number: String,
    /// Whatever was put on the Stream call, for a deployment that routes on its own fields.
    pub custom: BTreeMap<String, String>,
    /// When the call arrived, as the router wrote it.
    pub at: String,
}

impl InboundCall {
    fn of(frame: &Frame) -> Self {
        InboundCall {
            call_id: frame.text("call_id").into(),
            call_type: or(frame.text("call_type"), "default"),
            session_id: frame.text("session_id").into(),
            called_number: frame.text("called_number").into(),
            caller_number: frame.text("caller_number").into(),
            custom: frame
                .nested("custom")
                .map(|custom| {
                    custom
                        .iter()
                        .map(|(key, value)| {
                            let value = value
                                .as_str()
                                .map_or_else(|| value.to_string(), str::to_string);
                            (key.clone(), value)
                        })
                        .collect()
                })
                .unwrap_or_default(),
            at: frame.text("at").into(),
        }
    }
}

/// A message written to an agent that is not running, or to a running session whose agent
/// leaves text to dispatch.
///
/// Otherwise one written to an agent that is already running never arrives here: the router
/// answers it from that session, because that agent knows what has been said so far.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct InboundMessage {
    /// The channel it was written in, which is the conversation to answer in.
    pub channel_id: String,
    pub channel_type: String,
    /// Who to answer as, which names the channel replies are written into.
    pub agent_id: String,
    /// The stored agent config the router matched, if it matched one.
    pub config_id: String,
    /// The running session it was written to, when its agent leaves text to dispatch.
    /// Nothing has answered it: [`Dispatch::answer`] has the model do so.
    pub session_id: String,
    /// The request it was sent as, which the answer is created on. May be empty.
    pub request_id: String,
    pub text: String,
    /// The photos sent with it, as URLs to fetch. Empty when none was sent.
    pub images: Vec<InboundImage>,
    pub message_id: String,
    pub user_id: String,
    pub user_name: String,
    pub at: String,
}

impl InboundMessage {
    fn of(frame: &Frame) -> Self {
        InboundMessage {
            channel_id: frame.text("channel_id").into(),
            channel_type: or(frame.text("channel_type"), "agent"),
            agent_id: frame.text("agent_id").into(),
            config_id: frame.text("config_id").into(),
            session_id: frame.text("session_id").into(),
            request_id: frame.text("request_id").into(),
            text: frame.text("text").into(),
            images: images_of(frame),
            message_id: frame.text("message_id").into(),
            user_id: frame.text("user_id").into(),
            user_name: frame.text("user_name").into(),
            at: frame.text("at").into(),
        }
    }
}

/// A photo sent with an inbound message.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct InboundImage {
    pub url: String,
    /// Empty when the router does not know it.
    pub mime_type: String,
}

/// The photos a message frame carries. An entry with no URL is dropped, since there is
/// nothing to fetch, and so is one that is not an object.
fn images_of(frame: &Frame) -> Vec<InboundImage> {
    frame
        .get("images")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|entry| {
            let described = Frame(entry.as_object()?.clone());
            let url = described.text("url");
            (!url.is_empty()).then(|| InboundImage {
                url: url.into(),
                mime_type: described.text("mime_type").into(),
            })
        })
        .collect()
}

type CallHandler = Arc<dyn Fn(InboundCall) -> BoxFuture<'static, Result<()>> + Send + Sync>;
type MessageHandler = Arc<dyn Fn(InboundMessage) -> BoxFuture<'static, Result<()>> + Send + Sync>;

/// One set of functions this worker runs for every agent of the app.
#[derive(Clone)]
struct Hosting {
    tools: Tools,
    tool_timeout: Option<Duration>,
}

impl Hosting {
    fn declaration(&self) -> Value {
        let tools: Vec<Value> = self
            .tools
            .declared()
            .into_iter()
            .map(|tool| {
                let mut declared = json!({"name": tool.name, "description": tool.description, "parameters": tool.parameters});
                // Only what differs from the router's defaults, as a session declares them.
                if tool.interruptible == Some(true) {
                    declared["interruptible"] = json!(true);
                }
                if let Some(timeout_ms) = tool.timeout_ms.filter(|timeout| *timeout > 0) {
                    declared["timeout_ms"] = json!(timeout_ms);
                }
                if let Some(approval) = &tool.approval {
                    declared["approval"] = json!(approval);
                }
                declared
            })
            .collect();
        let timeout_ms = self
            .tool_timeout
            .map_or(0, |timeout| timeout.as_millis() as u64);
        json!({"type": "host_tools", "every_agent": true, "tools": tools, "timeout_ms": timeout_ms})
    }

    fn runs(&self, name: &str) -> bool {
        self.tools.declared().iter().any(|tool| tool.name == name)
    }
}

/// Waits for inbound calls and messages, and runs a handler for each one.
///
/// Neither arrives here first: a caller reached a Stream call over SIP, or somebody wrote in
/// a channel, and the router found out by webhook. So this connects out and waits, and the
/// router pushes work down the connection; nothing here has to be publicly reachable.
/// Several workers can wait at once and share the work.
///
/// Server side only: a worker is offered other people's callers.
///
/// ```no_run
/// # async fn example(client: vision_agents::Client) -> vision_agents::Result<()> {
/// use vision_agents::{Agent, Dispatch};
///
/// let dispatch = Dispatch::new(client);
/// dispatch.wait_for_call(|call| async move {
///     let session = Agent::new("support").answer(&call).await?;
///     session.wait().await;
///     Ok(())
/// });
/// dispatch.run().await
/// # }
/// ```
#[derive(Clone)]
pub struct Dispatch {
    inner: Arc<Inner>,
}

struct Inner {
    client: Client,
    capacity: u32,
    on_call: SyncMutex<Option<CallHandler>>,
    on_message: SyncMutex<Option<MessageHandler>>,
    hosted: SyncMutex<Vec<Hosting>>,
    /// Which session is answering which channel. A channel is one conversation, so the
    /// session that answered the last message on it should answer the next.
    answering: Mutex<HashMap<String, Arc<Session>>>,
    /// The calls and messages being handled, which is what the router counts against
    /// capacity. Hosted tool calls are not among them.
    handling: Arc<AtomicUsize>,
    worker_id: SyncMutex<String>,
    stop: CancellationToken,
    log_every: SyncMutex<Duration>,
    tool_calls: Arc<SyncMutex<ToolCallStats>>,
}

impl Dispatch {
    pub fn new(client: Client) -> Self {
        Dispatch::with_capacity(client, DEFAULT_CAPACITY)
    }

    /// A worker holding up to `capacity` calls at once. The router passes over a worker
    /// that is full rather than queueing behind it, so this is a promise about what this
    /// process can actually answer.
    pub fn with_capacity(client: Client, capacity: u32) -> Self {
        Dispatch {
            inner: Arc::new(Inner {
                client,
                capacity: capacity.max(1),
                on_call: SyncMutex::new(None),
                on_message: SyncMutex::new(None),
                hosted: SyncMutex::new(Vec::new()),
                answering: Mutex::new(HashMap::new()),
                handling: Arc::new(AtomicUsize::new(0)),
                worker_id: SyncMutex::new(String::new()),
                stop: CancellationToken::new(),
                log_every: SyncMutex::new(DEFAULT_LOG_EVERY),
                tool_calls: Default::default(),
            }),
        }
    }

    /// How often the worker logs how its hosted calls have gone so far: every minute unless
    /// set, and only when some arrived since the last time. Call before [`Dispatch::run`].
    pub fn log_every(&self, every: Duration) -> &Self {
        *self
            .inner
            .log_every
            .lock()
            .unwrap_or_else(PoisonError::into_inner) = every.max(Duration::from_millis(1));
        self
    }

    /// What the router calls this connection, once it has said.
    pub fn worker_id(&self) -> String {
        self.inner.worker_id.lock().expect("worker id").clone()
    }

    /// Registers what to do with an arriving call.
    ///
    /// The handler runs as its own task, so one long call does not stop the next from being
    /// answered. An error it returns is reported to the router with the call's `done`.
    pub fn wait_for_call<F, Fut>(&self, handler: F) -> &Self
    where
        F: Fn(InboundCall) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = Result<()>> + Send + 'static,
    {
        let handler: CallHandler = Arc::new(move |call| handler(call).boxed());
        *self.inner.on_call.lock().expect("handler") = Some(handler);
        self
    }

    /// Registers what to do with a message written to an agent that is not running, or to a
    /// session whose agent leaves text to dispatch. It runs as its own task, the way a call's
    /// handler does.
    pub fn wait_for_message<F, Fut>(&self, handler: F) -> &Self
    where
        F: Fn(InboundMessage) -> Fut + Send + Sync + 'static,
        Fut: Future<Output = Result<()>> + Send + 'static,
    {
        let handler: MessageHandler = Arc::new(move |message| handler(message).boxed());
        *self.inner.on_message.lock().expect("handler") = Some(handler);
        self
    }

    /// Runs the app's [`tools`](Client::tools) for every session they are offered to, whoever
    /// opened it.
    ///
    /// The tools are registered once on the client, for every agent: the router offers one to
    /// a session only where a tool group of its agent's agent.yaml names it, and sends every
    /// call to a worker hosting it. [`Client::run_dispatch`] does this alone, for a worker
    /// with no calls or messages to answer. `tool_timeout` is how long the router waits for
    /// one tool call to be answered before telling the model it failed, not how long the
    /// worker runs; `None` takes the router's default of 30 seconds. Call before
    /// [`Dispatch::run`].
    ///
    /// ```no_run
    /// # async fn example(client: vision_agents::Client) -> vision_agents::Result<()> {
    /// use vision_agents::Dispatch;
    ///
    /// client.tools().register(
    ///     "get_weather",
    ///     "The weather in a city",
    ///     serde_json::json!({"type": "object", "properties": {"city": {"type": "string"}}}),
    ///     async |arguments| Ok::<_, String>(format!("sunny in {}", arguments["city"])),
    /// );
    /// let dispatch = Dispatch::new(client.clone());
    /// dispatch.host(&client, None);
    /// dispatch.run().await
    /// # }
    /// ```
    pub fn host(&self, client: &Client, tool_timeout: Option<Duration>) -> &Self {
        self.inner.hosted.lock().expect("hosted").push(Hosting {
            tools: client.tools().clone(),
            tool_timeout,
        });
        self
    }

    /// The session answering on this message's channel, started if none is.
    ///
    /// The second message on a channel goes to the session that answered the first, which
    /// is still open and knows what has been said; only a channel nothing is answering calls
    /// `create`. Sessions are kept until this worker stops waiting. A message that already
    /// has a session is refused: answer it with [`Dispatch::answer`].
    pub async fn get_or_create_agent<F, Fut>(
        &self,
        message: &InboundMessage,
        create: F,
    ) -> Result<Arc<Session>>
    where
        F: FnOnce() -> Fut,
        Fut: Future<Output = Result<Agent>>,
    {
        if !message.session_id.is_empty() {
            return Err(Error::configuration(
                "a session is already holding this conversation; answer it there with answer",
            ));
        }
        let mut answering = self.inner.answering.lock().await;
        if let Some(open) = answering.get(&message.channel_id)
            && open.live()
        {
            return Ok(open.clone());
        }
        let session = Arc::new(create().await?.reply(message).await?);
        answering.insert(message.channel_id.clone(), session.clone());
        Ok(session)
    }

    /// Has the model answer a message written to a session whose agent leaves text to
    /// dispatch.
    ///
    /// The response is created with this worker's own credential acting for whoever wrote
    /// the message, so it reaches their conversation and goes to the model rather than back
    /// to a worker. It carries the message's request id, so the answer lands on it, and the
    /// photos sent with it, by the URLs the router handed over.
    pub async fn answer(&self, message: &InboundMessage) -> Result<AgentResponse> {
        if message.session_id.is_empty() {
            return Err(Error::configuration(
                "no session is holding this message; open one with get_or_create_agent",
            ));
        }
        Responses::new(
            self.inner.client.acting_for(&message.user_id)?,
            &message.session_id,
        )
        .create_answering(
            &types::CreateResponseRequest {
                text: message.text.clone(),
                images: (!message.images.is_empty()).then(|| {
                    message
                        .images
                        .iter()
                        .map(|image| types::ImageSource {
                            url: image.url.clone(),
                            ..Default::default()
                        })
                        .collect()
                }),
                ..Default::default()
            },
            (!message.request_id.is_empty()).then(|| message.request_id.clone()),
        )
        .await
    }

    /// Waits for calls, messages and hosted tool calls until the router closes the
    /// connection, refuses the tools this worker hosts, or [`Dispatch::stop`] is called.
    ///
    /// Work still being handled is waited for on the way out, because dropping a call would
    /// hang up on whoever is talking.
    pub async fn run(&self) -> Result<()> {
        let (on_call, on_message, hosted) = (
            self.inner.on_call.lock().expect("handler").clone(),
            self.inner.on_message.lock().expect("handler").clone(),
            self.inner.hosted.lock().expect("hosted").clone(),
        );
        if on_call.is_none() && on_message.is_none() && hosted.is_empty() {
            return Err(Error::configuration(
                "register a handler with wait_for_call or wait_for_message, or host tools, first",
            ));
        }
        let logging = self.inner.client.logging().clone();
        let hosted_names: Vec<String> = hosted
            .iter()
            .flat_map(|offer| offer.tools.names())
            .collect();
        if !hosted_names.is_empty() {
            logging.log(
                Level::Info,
                &format!(
                    "running tool dispatch for tools: [{}]",
                    hosted_names.join(", ")
                ),
            );
        }
        let log_every = *self
            .inner
            .log_every
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        let mut summing = tokio::time::interval_at(Instant::now() + log_every, log_every);

        // Always said, even when it is nothing: a worker that only hosts tools answers neither.
        let handles: Vec<&str> = [
            (on_call.is_some(), "call"),
            (on_message.is_some(), "message"),
        ]
        .into_iter()
        .filter_map(|(handled, kind)| handled.then_some(kind))
        .collect();
        let socket = self
            .inner
            .client
            .socket(&format!(
                "/v1/dispatch?capacity={}&active={}&handles={}",
                self.inner.capacity,
                self.inner.handling.load(Ordering::SeqCst),
                handles.join(",")
            ))
            .await?;
        let (sender, mut receiver) = (socket.sender, socket.receiver);
        let mut running: JoinSet<()> = JoinSet::new();
        let started = Instant::now();
        let mut latency_ms = 0.0;
        let mut report = tokio::time::interval_at(Instant::now() + REPORT_EVERY, REPORT_EVERY);
        let mut failure = None;
        // The hosted calls running, by what tool_cancel names them by.
        let hosted_calls: Arc<SyncMutex<HashMap<String, AbortHandle>>> = Default::default();
        let holds = Holds::default();

        loop {
            while running.try_join_next().is_some() {}
            let incoming = tokio::select! {
                _ = self.inner.stop.cancelled() => break,
                _ = report.tick() => {
                    tell(&sender, json!({"type": "load", "active_agents": running.len(), "latency_ms": latency_ms})).await;
                    // Timed from this side, because this is the side audio crosses.
                    tell(&sender, json!({"type": "ping", "at": started.elapsed().as_secs_f64()})).await;
                    continue;
                }
                _ = summing.tick(), if !hosted_names.is_empty() => {
                    self.log_tool_calls();
                    continue;
                }
                incoming = receiver.next() => incoming,
            };
            let frame = match incoming {
                Some(Ok(Incoming::Frame(frame))) => frame,
                Some(Ok(Incoming::Audio(_))) => continue,
                Some(Err(_)) | None => break,
            };

            match frame.kind() {
                "call" => {
                    let work_id = frame.text("work_id").to_string();
                    match on_call.clone() {
                        Some(handler) => {
                            let call = InboundCall::of(&frame);
                            self.work(&mut running, &sender, work_id, move || handler(call));
                        }
                        None => {
                            tell(
                                &sender,
                                done(&work_id, Some("this worker answers no calls".into())),
                            )
                            .await
                        }
                    }
                }
                "message" => {
                    let work_id = frame.text("work_id").to_string();
                    match on_message.clone() {
                        Some(handler) => {
                            let message = InboundMessage::of(&frame);
                            self.work(&mut running, &sender, work_id, move || handler(message));
                        }
                        None => {
                            tell(
                                &sender,
                                done(&work_id, Some("this worker answers no messages".into())),
                            )
                            .await
                        }
                    }
                }
                "ready" => {
                    *self.inner.worker_id.lock().expect("worker id") =
                        frame.text("worker_id").into();
                    for offer in &hosted {
                        tell(&sender, offer.declaration()).await;
                    }
                }
                // Not awaited inline: a tool can take a minute, and this socket also delivers the next.
                "tool_call" if !to_run(&frame) => {}
                "tool_call" => {
                    let (id, name) = (frame.text("id").to_string(), frame.text("name").to_string());
                    let Some(offer) = hosted.iter().find(|offer| offer.runs(&name)) else {
                        logging.log(
                            Level::Warn,
                            &format!(
                                "the router sent a call of {name}, which this worker does not run"
                            ),
                        );
                        tell(&sender, json!({"type": "tool_result", "tool_call_id": id, "id": id, "error": format!("this worker does not run {name}")})).await;
                        continue;
                    };
                    let key = hosted_key(&frame);
                    let line = Line {
                        sender: sender.clone(),
                        holds: holds.clone(),
                        key: key.clone(),
                    };
                    let tool_call_context = ToolCallContext::of(&frame, "", line);
                    let (tools, arguments, called) = (
                        offer.tools.clone(),
                        frame.text("arguments").to_string(),
                        name.clone(),
                    );
                    let begun = std::time::Instant::now();
                    // Spawned here rather than in the task below, so a tool_cancel read next finds it.
                    let calling = tokio::spawn(async move {
                        tools
                            .call_with_tool_call_context(&called, &arguments, tool_call_context)
                            .await
                    });
                    hosted_calls
                        .lock()
                        .expect("hosted calls")
                        .insert(key.clone(), calling.abort_handle());
                    let (sender, hosted_calls, holds, logging, tool_calls) = (
                        sender.clone(),
                        hosted_calls.clone(),
                        holds.clone(),
                        logging.clone(),
                        self.inner.tool_calls.clone(),
                    );
                    running.spawn(async move {
                        let outcome = calling.await;
                        holds.forget(&key);
                        // Gone from the table means cancelled: the model has moved on without it.
                        if hosted_calls.lock().expect("hosted calls").remove(&key).is_none() {
                            return;
                        }
                        let (result, failure) = match outcome {
                            Ok(Ok(output)) => (json!({"type": "tool_result", "tool_call_id": id, "id": id, "output": output}), None),
                            Ok(Err(error)) => (json!({"type": "tool_result", "tool_call_id": id, "id": id, "error": error}), Some(error)),
                            Err(_) => {
                                let error = "the tool panicked".to_string();
                                (json!({"type": "tool_result", "tool_call_id": id, "id": id, "error": error}), Some(error))
                            }
                        };
                        if let Some(failure) = &failure {
                            logging.log(Level::Warn, &format!("tool {name} failed: {failure}"));
                        }
                        tool_calls
                            .lock()
                            .unwrap_or_else(PoisonError::into_inner)
                            .add(begun.elapsed(), failure.is_some());
                        tell(&sender, result).await;
                    });
                }
                "tool_held" => holds.answer(&hosted_key(&frame), true),
                // A call held through interruptions is not cancelled by one.
                "tool_cancel" => {
                    let key = hosted_key(&frame);
                    holds.answer(&key, false);
                    if !holds.held(&key)
                        && let Some(calling) =
                            hosted_calls.lock().expect("hosted calls").remove(&key)
                    {
                        calling.abort();
                    }
                }
                "hosting_refused" => {
                    // A worker whose tools were refused is one nobody will call.
                    failure = Some(Error::Failed {
                        operation: "dispatch".into(),
                        message: format!(
                            "the router refused to host tools: {}",
                            frame.text("reason")
                        ),
                    });
                    break;
                }
                "pong" => {
                    latency_ms = (started.elapsed().as_secs_f64() - frame.number("at")) * 1000.0
                }
                _ => {}
            }
        }

        while running.join_next().await.is_some() {}
        self.log_tool_calls();
        let answering: Vec<Arc<Session>> = self
            .inner
            .answering
            .lock()
            .await
            .drain()
            .map(|(_, session)| session)
            .collect();
        for session in answering {
            session.close().await;
        }
        sender.close().await;
        failure.map_or(Ok(()), Err)
    }

    /// Stops waiting. Work already being handled is still waited for by `run`.
    pub fn stop(&self) {
        self.inner.stop.cancel();
    }

    /// Sums up the hosted calls handled so far, unless none arrived since the last summary.
    fn log_tool_calls(&self) {
        let summary = self
            .inner
            .tool_calls
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .summary();
        if let Some(summary) = summary {
            self.inner.client.logging().log(Level::Info, &summary);
        }
    }

    /// Runs one call or message as its own task, then tells the router it is `done`, which is
    /// what gives this worker its room back.
    fn work<F>(&self, running: &mut JoinSet<()>, sender: &SocketSender, work_id: String, start: F)
    where
        F: FnOnce() -> BoxFuture<'static, Result<()>> + Send + 'static,
    {
        let (sender, handling) = (sender.clone(), self.inner.handling.clone());
        handling.fetch_add(1, Ordering::SeqCst);
        running.spawn(async move {
            // Spawned again so a handler that panics is reported like one that failed.
            let error = match tokio::spawn(async move { start().await }).await {
                Ok(Ok(())) => None,
                Ok(Err(error)) => Some(error.to_string()),
                Err(_) => Some("the handler panicked".to_string()),
            };
            handling.fetch_sub(1, Ordering::SeqCst);
            tell(&sender, done(&work_id, error)).await;
        });
    }
}

/// How the hosted calls answered so far went, for the log.
#[derive(Default)]
struct ToolCallStats {
    handled: u64,
    errors: u64,
    total: Duration,
    /// The latest `TIMINGS_KEPT` durations, oldest first.
    recent: VecDeque<Duration>,
    /// `handled` when the last summary was written, so a quiet worker repeats nothing.
    summarized: u64,
}

impl ToolCallStats {
    fn add(&mut self, took: Duration, failed: bool) {
        self.handled += 1;
        self.total += took;
        if failed {
            self.errors += 1;
        }
        if self.recent.len() == TIMINGS_KEPT {
            self.recent.pop_front();
        }
        self.recent.push_back(took);
    }

    /// One line on every call so far, or `None` when none arrived since the last one.
    fn summary(&mut self) -> Option<String> {
        if self.handled == self.summarized {
            return None;
        }
        self.summarized = self.handled;
        let mut sorted: Vec<Duration> = self.recent.iter().copied().collect();
        sorted.sort_unstable();
        let rank = (sorted.len() * 99).div_ceil(100);
        let p99 = sorted
            .get(rank.saturating_sub(1))
            .copied()
            .unwrap_or_default();
        let average = self.total.as_secs_f64() * 1000.0 / self.handled as f64;
        Some(format!(
            "so far handled {}: {} average, {} p99, {}% success rate, {}",
            counted(self.handled, "tool call"),
            duration(average),
            duration(p99.as_secs_f64() * 1000.0),
            success_rate(self.handled, self.errors),
            counted(self.errors, "error"),
        ))
    }
}

fn counted(count: u64, noun: &str) -> String {
    format!("{count} {noun}{}", if count == 1 { "" } else { "s" })
}

/// Milliseconds as a person reads them: `1.2 s`, `42 ms`, or `3.4 ms` when that short.
fn duration(ms: f64) -> String {
    if ms >= 1000.0 {
        format!("{:.1} s", ms / 1000.0)
    } else if ms < 10.0 {
        format!("{ms:.1} ms")
    } else {
        format!("{} ms", ms.round())
    }
}

/// The share of calls that did not fail, to a tenth of a percent, rounded down so a worker
/// with one failure in a thousand never reads 100%.
fn success_rate(handled: u64, errors: u64) -> String {
    let tenths = (handled - errors) * 1000 / handled;
    if tenths.is_multiple_of(10) {
        (tenths / 10).to_string()
    } else {
        format!("{}.{}", tenths / 10, tenths % 10)
    }
}

/// The frame that ends one piece of work, with what went wrong if anything did.
/// What `tool_cancel` and `tool_held` name a hosted call by: ids are only unique within a
/// session, and one worker runs calls for many.
fn hosted_key(frame: &Frame) -> String {
    format!("{}/{}", frame.text("session_id"), frame.text("id"))
}

fn done(work_id: &str, error: Option<String>) -> Value {
    let mut done = json!({"type": "done", "work_id": work_id});
    if let Some(error) = error {
        done["error"] = error.into();
    }
    done
}

/// Sends a frame if the socket is still there. None of these is something a call depends on.
async fn tell(sender: &SocketSender, frame: Value) {
    if sender.open() {
        let _ = sender.send(&frame).await;
    }
}

fn or(value: &str, fallback: &str) -> String {
    if value.is_empty() {
        fallback.into()
    } else {
        value.into()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn durations_read_as_a_person_says_them() {
        assert_eq!(duration(3.44), "3.4 ms");
        assert_eq!(duration(42.4), "42 ms");
        assert_eq!(duration(999.4), "999 ms");
        assert_eq!(duration(1234.0), "1.2 s");
    }

    #[test]
    fn the_success_rate_is_rounded_down_to_a_tenth() {
        assert_eq!(success_rate(10, 1), "90");
        assert_eq!(success_rate(1000, 1), "99.9");
        assert_eq!(success_rate(3, 1), "66.6");
        assert_eq!(success_rate(1, 0), "100");
    }

    #[test]
    fn a_summary_is_written_once_per_batch_of_calls() {
        let mut stats = ToolCallStats::default();
        assert_eq!(stats.summary(), None);
        for ms in 1..=10 {
            stats.add(Duration::from_millis(ms * 10), ms == 10);
        }
        assert_eq!(
            stats.summary().as_deref(),
            Some(
                "so far handled 10 tool calls: 55 ms average, 100 ms p99, 90% success rate, 1 error"
            )
        );
        assert_eq!(stats.summary(), None);
        stats.add(Duration::from_millis(1), false);
        assert!(
            stats
                .summary()
                .unwrap()
                .starts_with("so far handled 11 tool calls")
        );
    }

    #[test]
    fn the_p99_is_taken_over_the_latest_calls_only() {
        let mut stats = ToolCallStats::default();
        for _ in 0..TIMINGS_KEPT {
            stats.add(Duration::from_secs(5), false);
        }
        for _ in 0..TIMINGS_KEPT {
            stats.add(Duration::from_millis(20), false);
        }
        assert_eq!(
            stats.summary().as_deref(),
            Some(
                "so far handled 2000 tool calls: 2.5 s average, 20 ms p99, 100% success rate, 0 errors"
            )
        );
    }
}
