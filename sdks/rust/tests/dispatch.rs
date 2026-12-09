mod support;

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex as StdMutex};
use std::time::Duration;

use axum::http::Method;
use serde_json::json;
use support::{Server, claims, response, session};
use tokio::sync::mpsc;
use vision_agents::{
    Agent, Client, ClientOptions, Dispatch, Error, InboundCall, InboundImage, InboundMessage,
    Level, Logging, ToolCallContext, ToolCallUpdate, types,
};

fn stream_support(client: Client) -> Client {
    client.tools().register(
        "investigate_sdk",
        "Read SDK source",
        json!({"type": "object", "properties": {"sdk": {"type": "string"}}}),
        async |arguments| {
            if arguments["sdk"] == "slow" {
                tokio::time::sleep(Duration::from_millis(300)).await;
            }
            Ok::<_, String>(format!("read {}", arguments["sdk"].as_str().unwrap_or("")))
        },
    );
    client
}

#[tokio::test]
async fn a_hosted_function_is_declared_and_answered_over_the_dispatch_socket() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    dispatch.host(
        &stream_support(server.client()),
        Some(Duration::from_secs(60)),
    );

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    assert_eq!(socket.query, "capacity=4&active=0&handles=");
    socket
        .send(json!({"type": "ready", "worker_id": "w-1"}))
        .await;
    assert_eq!(
        socket.expect("host_tools").await,
        json!({
            "type": "host_tools",
            "every_agent": true,
            "tools": [{
                "name": "investigate_sdk",
                "description": "Read SDK source",
                "parameters": {"type": "object", "properties": {"sdk": {"type": "string"}}},
            }],
            "timeout_ms": 60000,
        })
    );
    socket
        .send(json!({"type": "hosting", "every_agent": true, "tools": ["investigate_sdk"]}))
        .await;

    socket
        .send(json!({"type": "tool_call", "id": "call-1", "session_id": "s", "name": "investigate_sdk", "arguments": r#"{"sdk":"slow"}"#}))
        .await;
    socket
        .send(json!({"type": "tool_call", "id": "call-2", "session_id": "s", "name": "investigate_sdk", "arguments": r#"{"sdk":"android"}"#}))
        .await;
    socket
        .send(json!({"type": "tool_call", "id": "call-3", "session_id": "s", "name": "deploy", "arguments": "{}"}))
        .await;

    let mut answered = Vec::new();
    for _ in 0..3 {
        answered.push(socket.expect("tool_result").await);
    }
    // The slow call does not hold up the others, which answer in whichever order they finish.
    assert_eq!(
        answered.pop().unwrap(),
        json!({"type": "tool_result", "tool_call_id": "call-1", "id": "call-1", "output": "read slow"})
    );
    answered.sort_by_key(|result| result["id"].as_str().unwrap().to_string());
    assert_eq!(
        answered,
        vec![
            json!({"type": "tool_result", "tool_call_id": "call-2", "id": "call-2", "output": "read android"}),
            json!({"type": "tool_result", "tool_call_id": "call-3", "id": "call-3", "error": "this worker does not run deploy"}),
        ]
    );

    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_worker_tells_the_router_what_it_hosts_every_time_it_is_ready() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    dispatch.host(&stream_support(server.client()), None);

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    for worker in ["w-1", "w-2"] {
        socket
            .send(json!({"type": "ready", "worker_id": worker}))
            .await;
        let declared = socket.expect("host_tools").await;
        assert_eq!(declared["every_agent"], true);
        assert_eq!(declared["timeout_ms"], 0);
    }

    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_worker_whose_tools_are_refused_stops_waiting() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    dispatch.host(&stream_support(server.client()), None);

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "hosting_refused", "reason": "hosting no tools is not hosting"}))
        .await;

    let refused = running.await.unwrap().unwrap_err();
    assert!(matches!(refused, Error::Failed { .. }));
    assert_eq!(
        refused.to_string(),
        "dispatch: the router refused to host tools: hosting no tools is not hosting"
    );
}

#[tokio::test]
async fn run_dispatch_runs_the_clients_tools_for_every_agent() {
    let server = Server::start().await;
    let client = stream_support(server.client());

    let running = tokio::spawn(async move { client.run_dispatch().await });
    let mut socket = server.accept().await;
    assert_eq!(socket.query, "capacity=4&active=0&handles=");
    socket
        .send(json!({"type": "ready", "worker_id": "w-1"}))
        .await;
    let declared = socket.expect("host_tools").await;
    assert_eq!(declared["every_agent"], true);
    assert_eq!(declared["tools"][0]["name"], "investigate_sdk");
    socket
        .send(json!({"type": "tool_call", "id": "call-1", "session_id": "s", "name": "investigate_sdk", "arguments": r#"{"sdk":"ios"}"#}))
        .await;
    assert_eq!(socket.expect("tool_result").await["output"], "read ios");
    socket.close().await;
    running.await.unwrap().unwrap();
}

type Lines = Arc<StdMutex<Vec<(Level, String)>>>;

/// `client` with its log lines kept, for reading back.
fn logged(client: Client) -> (Client, Lines) {
    let lines: Lines = Default::default();
    let kept = lines.clone();
    let client = client.with_logging(Logging::custom(move |level, line| {
        kept.lock().unwrap().push((level, line.to_string()));
    }));
    (client, lines)
}

fn read(lines: &Lines) -> Vec<(Level, String)> {
    lines.lock().unwrap().clone()
}

fn summaries(lines: &Lines) -> Vec<String> {
    read(lines)
        .into_iter()
        .filter(|(_, line)| line.contains("so far"))
        .map(|(level, line)| {
            assert_eq!(level, Level::Info, "{line}");
            line
        })
        .collect()
}

/// Whether `text` is a duration as the summary writes one, such as `42 ms` or `1.2 s`.
fn is_duration(text: &str) -> bool {
    let Some((number, unit)) = text.split_once(' ') else {
        return false;
    };
    matches!(unit, "ms" | "s") && number.parse::<f64>().is_ok()
}

/// Checks a summary's two durations, between `opening` and `closing`.
fn assert_summary(line: &str, opening: &str, closing: &str) {
    let timings = line
        .strip_prefix(opening)
        .and_then(|rest| rest.strip_suffix(closing))
        .unwrap_or_else(|| panic!("{line}"));
    let (average, p99) = timings.split_once(", ").unwrap_or_else(|| panic!("{line}"));
    let average = average.strip_suffix(" average").unwrap_or_default();
    let p99 = p99.strip_suffix(" p99").unwrap_or_default();
    assert!(is_duration(average) && is_duration(p99), "{line}");
}

#[test]
fn a_client_logs_to_standard_error_unless_told_otherwise() {
    assert!(matches!(ClientOptions::default().logging, Logging::Stderr));
    let client = Client::new(ClientOptions {
        url: Some("http://localhost:1".into()),
        customer_id: Some("examples".into()),
        ..Default::default()
    })
    .unwrap();
    assert!(matches!(client.logging(), Logging::Stderr));
    assert!(matches!(
        client.with_logging(Logging::Off).logging(),
        Logging::Off
    ));
}

#[tokio::test]
async fn a_worker_logs_the_tools_it_runs_a_tool_that_fails_and_how_its_calls_went() {
    let server = Server::start().await;
    let (client, lines) = logged(server.client());
    client
        .tools()
        .register("lookup", "Look up", json!({}), |_| async {
            Ok::<_, String>("found")
        });
    client
        .tools()
        .register("broken", "Fail", json!({}), |_| async {
            Err::<String, _>("no such order")
        });
    let dispatch = Dispatch::new(client.clone());
    dispatch
        .host(&client, None)
        .log_every(Duration::from_millis(150));

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    // In the order the tools were registered, not by name.
    assert_eq!(
        read(&lines),
        [(
            Level::Info,
            "[stream-agents] running tool dispatch for tools: [lookup, broken]".to_string()
        )]
    );

    socket
        .send(json!({"type": "tool_call", "id": "c1", "session_id": "s", "name": "lookup", "arguments": "{}"}))
        .await;
    socket.expect("tool_result").await;
    socket
        .send(json!({"type": "tool_call", "id": "c2", "session_id": "s", "name": "broken", "arguments": "{}"}))
        .await;
    socket.expect("tool_result").await;
    assert_eq!(
        read(&lines)[1],
        (
            Level::Warn,
            "[stream-agents] tool broken failed: no such order".to_string()
        )
    );
    // Not one of this worker's calls, so not counted among them.
    socket
        .send(json!({"type": "tool_call", "id": "c3", "session_id": "s", "name": "deploy", "arguments": "{}"}))
        .await;
    socket.expect("tool_result").await;
    assert_eq!(
        read(&lines)[2],
        (
            Level::Warn,
            "[stream-agents] the router sent a call of deploy, which this worker does not run"
                .to_string()
        )
    );

    tokio::time::sleep(Duration::from_millis(400)).await;
    let summed = summaries(&lines);
    assert_eq!(
        summed.len(),
        1,
        "a quiet worker repeated its summary: {summed:?}"
    );
    assert_summary(
        &summed[0],
        "[stream-agents] so far handled 2 tool calls: ",
        ", 50% success rate, 1 error",
    );

    dispatch.stop();
    running.await.unwrap().unwrap();
    assert_eq!(
        summaries(&lines).len(),
        1,
        "nothing new to sum up on the way out"
    );
}

#[tokio::test]
async fn run_dispatch_sums_up_its_calls_as_it_ends() {
    let server = Server::start().await;
    let (client, lines) = logged(stream_support(server.client()));

    let running = tokio::spawn(async move { client.run_dispatch().await });
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "tool_call", "id": "c1", "session_id": "s", "name": "investigate_sdk", "arguments": r#"{"sdk":"ios"}"#}))
        .await;
    socket.expect("tool_result").await;
    socket.close().await;
    running.await.unwrap().unwrap();

    let logged = read(&lines);
    assert_eq!(logged.len(), 2, "{logged:?}");
    assert_eq!(
        logged[0].1,
        "[stream-agents] running tool dispatch for tools: [investigate_sdk]"
    );
    assert_summary(
        &logged[1].1,
        "[stream-agents] so far handled 1 tool call: ",
        ", 100% success rate, 0 errors",
    );
}

#[tokio::test]
async fn a_worker_logs_nothing_once_the_clients_logging_is_off() {
    let server = Server::start().await;
    let (client, lines) = logged(stream_support(server.client()));
    let quiet = client.with_logging(Logging::Off);

    let running = tokio::spawn(async move { quiet.run_dispatch().await });
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "tool_call", "id": "c1", "session_id": "s", "name": "investigate_sdk", "arguments": "{}"}))
        .await;
    socket.expect("tool_result").await;
    socket
        .send(json!({"type": "tool_call", "id": "c2", "session_id": "s", "name": "deploy", "arguments": "{}"}))
        .await;
    socket.expect("tool_result").await;
    socket.close().await;
    running.await.unwrap().unwrap();

    let logged = read(&lines);
    assert!(logged.is_empty(), "{logged:?}");
}

#[tokio::test]
async fn a_worker_answers_calls_and_tells_the_router_how_each_went() {
    let server = Server::start().await;
    let dispatch = Dispatch::with_capacity(server.backend(), 2);
    let (answered, mut calls) = mpsc::unbounded_channel::<InboundCall>();
    dispatch.wait_for_call(move |call| {
        let answered = answered.clone();
        async move {
            answered.send(call.clone()).unwrap();
            if call.call_id == "refused" {
                return Err(Error::Configuration("nobody is free".into()));
            }
            Ok(())
        }
    });

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    assert_eq!(socket.path, "/v1/dispatch");
    assert_eq!(socket.query, "capacity=2&active=0&handles=call&api_key=key");
    assert_eq!(socket.header("stream-auth-type"), "");
    assert_eq!(claims(socket.header("authorization"))["kind"], "server");
    assert!(
        socket
            .header("sec-websocket-protocol")
            .starts_with("stream-agents.v1, stream-auth.")
    );

    socket
        .send(json!({"type": "ready", "worker_id": "w-1"}))
        .await;
    socket
        .send(json!({"type": "call", "work_id": "work-1", "call_id": "c1", "session_id": "c1", "called_number": "+15550100", "custom": {"tier": "gold", "seats": 3}}))
        .await;
    assert_eq!(
        socket.expect("done").await,
        json!({"type": "done", "work_id": "work-1"})
    );
    socket
        .send(json!({"type": "call", "work_id": "work-2", "call_id": "refused"}))
        .await;
    assert_eq!(
        socket.expect("done").await,
        json!({"type": "done", "work_id": "work-2", "error": "nobody is free"})
    );

    let first = calls.recv().await.unwrap();
    assert_eq!(first.call_type, "default");
    assert_eq!(first.session_id, "c1");
    assert_eq!(first.called_number, "+15550100");
    assert_eq!(first.custom["tier"], "gold");
    assert_eq!(first.custom["seats"], "3");
    assert_eq!(dispatch.worker_id(), "w-1");

    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_handler_that_panics_is_a_call_nobody_took() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    dispatch.wait_for_call(|_| async { panic!("the handler fell over") });

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "call", "work_id": "work-1", "call_id": "c1"}))
        .await;

    assert_eq!(
        socket.expect("done").await,
        json!({"type": "done", "work_id": "work-1", "error": "the handler panicked"})
    );
    socket.close().await;
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn work_in_flight_is_finished_before_the_worker_stops() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    let finished = Arc::new(AtomicUsize::new(0));
    {
        let finished = finished.clone();
        dispatch.wait_for_call(move |_| {
            let finished = finished.clone();
            async move {
                tokio::time::sleep(Duration::from_millis(200)).await;
                finished.fetch_add(1, Ordering::SeqCst);
                Ok(())
            }
        });
    }

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    socket.send(json!({"type": "call", "call_id": "c1"})).await;
    tokio::time::sleep(Duration::from_millis(50)).await;
    dispatch.stop();
    running.await.unwrap().unwrap();

    assert_eq!(finished.load(Ordering::SeqCst), 1);
}

#[tokio::test]
async fn a_worker_with_no_handler_is_refused() {
    let server = Server::start().await;

    let refused = Dispatch::new(server.client()).run().await;

    assert!(matches!(refused, Err(Error::Configuration(_))));
}

#[tokio::test]
async fn the_second_message_on_a_channel_goes_to_the_session_that_answered_the_first() {
    let server = Server::start().await;
    server.route(Method::POST, "/v1/agents/sessions", 201, session("s1"));
    server.route(
        Method::POST,
        "/v1/agents/sessions/s1/responses",
        201,
        response("r1", "s1"),
    );
    let dispatch = Dispatch::new(server.client());
    let created = Arc::new(AtomicUsize::new(0));
    let (replied, mut replies) = mpsc::unbounded_channel::<String>();
    {
        let (dispatch_for_handler, client, created) =
            (dispatch.clone(), server.client(), created.clone());
        dispatch.wait_for_message(move |message| {
            let (dispatch, client, created, replied) = (
                dispatch_for_handler.clone(),
                client.clone(),
                created.clone(),
                replied.clone(),
            );
            async move {
                let session = dispatch
                    .get_or_create_agent(&message, || async move {
                        created.fetch_add(1, Ordering::SeqCst);
                        Ok(Agent::new("support").client(client))
                    })
                    .await?;
                session.responses.create(&message.text).await?;
                replied.send(session.id().to_string()).unwrap();
                Ok(())
            }
        });
    }

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut worker = server.accept().await;
    worker
        .send(json!({"type": "message", "channel_id": "c1", "agent_id": "support-bot", "text": "hello"}))
        .await;
    let mut conversation = server.accept().await;
    assert_eq!(replies.recv().await.unwrap(), "s1");

    worker
        .send(json!({"type": "message", "channel_id": "c1", "text": "again"}))
        .await;
    replies.recv().await.unwrap();

    assert_eq!(created.load(Ordering::SeqCst), 1);
    let asked: Vec<_> = server
        .requests(Method::POST, "/v1/agents/sessions/s1/responses")
        .into_iter()
        .map(|seen| seen.body["text"].clone())
        .collect();
    assert_eq!(asked, ["hello", "again"]);
    let sent = server.request(Method::POST, "/v1/agents/sessions").body;
    assert_eq!(sent["agent_id"], "support-bot");

    dispatch.stop();
    conversation.expect("close").await;
    conversation.close().await;
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_message_nobody_handles_is_done_with_an_error() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    dispatch.wait_for_call(|_| async { Ok(()) });

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "message", "work_id": "work-1", "channel_id": "c1", "text": "hello"}))
        .await;

    assert_eq!(
        socket.expect("done").await,
        json!({"type": "done", "work_id": "work-1", "error": "this worker answers no messages"})
    );
    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_message_left_to_dispatch_is_answered_on_its_session_for_whoever_wrote_it() {
    let server = Server::start().await;
    server.route(
        Method::POST,
        "/v1/agents/sessions/s1/responses",
        201,
        response("r1", "s1"),
    );
    let dispatch = Dispatch::new(server.backend());
    let (handled, mut messages) = mpsc::unbounded_channel::<InboundMessage>();
    {
        let worker = dispatch.clone();
        dispatch.wait_for_message(move |message| {
            let (worker, handled) = (worker.clone(), handled.clone());
            async move {
                handled.send(message.clone()).unwrap();
                worker.answer(&message).await?;
                Ok(())
            }
        });
    }

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    assert_eq!(
        socket.query,
        "capacity=4&active=0&handles=message&api_key=key"
    );
    socket
        .send(json!({"type": "message", "work_id": "work-1", "session_id": "s1", "request_id": "req-1",
                     "agent_id": "support", "user_id": "ada", "text": "where is my order?"}))
        .await;
    assert_eq!(
        socket.expect("done").await,
        json!({"type": "done", "work_id": "work-1"})
    );

    let message = messages.recv().await.unwrap();
    assert_eq!(
        (message.session_id.as_str(), message.request_id.as_str()),
        ("s1", "req-1")
    );
    let sent = server.request(Method::POST, "/v1/agents/sessions/s1/responses");
    assert_eq!(
        sent.body,
        json!({"text": "where is my order?", "request_id": "req-1"})
    );
    assert_eq!(sent.header("x-stream-user-id"), "");
    assert_eq!(sent.header("stream-auth-type"), "");
    let c = claims(sent.header("authorization"));
    assert_eq!(c["kind"], "server");
    assert_eq!(c["user_id"], "ada");

    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_message_carries_the_photos_its_frame_names_by_url() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    let (handled, mut messages) = mpsc::unbounded_channel::<InboundMessage>();
    dispatch.wait_for_message(move |message| {
        let handled = handled.clone();
        async move {
            handled.send(message).unwrap();
            Ok(())
        }
    });

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    let photo = |url: &str, mime_type: &str| InboundImage {
        url: url.into(),
        mime_type: mime_type.into(),
    };
    let cases = [
        (json!(null), vec![]),
        (json!([]), vec![]),
        (json!({}), vec![]),
        (json!("https://example.com/cat.png"), vec![]),
        (
            json!([
                {"url": "https://example.com/cat.png", "mime_type": "image/png"},
                {"url": "https://example.com/dog.jpg"},
                {"url": "https://example.com/owl.webp", "mime_type": 7},
                "https://example.com/bare.png",
                null,
                {},
                {"url": ""},
                {"url": 5, "mime_type": "image/png"},
                {"mime_type": "image/png"},
            ]),
            vec![
                photo("https://example.com/cat.png", "image/png"),
                photo("https://example.com/dog.jpg", ""),
                photo("https://example.com/owl.webp", ""),
            ],
        ),
    ];
    socket
        .send(json!({"type": "message", "work_id": "absent", "channel_id": "c1", "text": "hi"}))
        .await;
    socket.expect("done").await;
    assert_eq!(messages.recv().await.unwrap().images, vec![]);
    for (images, expected) in cases {
        socket
            .send(json!({"type": "message", "work_id": "w", "channel_id": "c1", "text": "hi", "images": images}))
            .await;
        socket.expect("done").await;
        assert_eq!(
            messages.recv().await.unwrap().images,
            expected,
            "images: {images}"
        );
    }

    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn an_answer_shows_the_model_the_photos_on_the_request_the_message_was_sent_as() {
    let server = Server::start().await;
    server.route(
        Method::POST,
        "/v1/agents/sessions/s1/responses",
        201,
        response("r1", "s1"),
    );
    let dispatch = Dispatch::new(server.backend());
    {
        let worker = dispatch.clone();
        dispatch.wait_for_message(move |message| {
            let worker = worker.clone();
            async move {
                worker.answer(&message).await?;
                Ok(())
            }
        });
    }

    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "message", "work_id": "work-1", "session_id": "s1", "request_id": "req-1",
                     "agent_id": "support", "user_id": "ada", "text": "is this broken?",
                     "images": [{"url": "https://example.com/screen.png", "mime_type": "image/png"},
                                {"url": "https://example.com/back.jpg"}]}))
        .await;
    assert_eq!(
        socket.expect("done").await,
        json!({"type": "done", "work_id": "work-1"})
    );
    socket
        .send(
            json!({"type": "message", "work_id": "work-2", "session_id": "s1",
                     "agent_id": "support", "user_id": "ada", "text": "and this?",
                     "images": [{"url": "https://example.com/side.png"}]}),
        )
        .await;
    assert_eq!(
        socket.expect("done").await,
        json!({"type": "done", "work_id": "work-2"})
    );

    let sent: Vec<_> = server
        .requests(Method::POST, "/v1/agents/sessions/s1/responses")
        .into_iter()
        .map(|seen| seen.body)
        .collect();
    assert_eq!(
        sent,
        vec![
            json!({"text": "is this broken?", "request_id": "req-1",
                   "images": [{"url": "https://example.com/screen.png"},
                              {"url": "https://example.com/back.jpg"}]}),
            json!({"text": "and this?", "images": [{"url": "https://example.com/side.png"}]}),
        ]
    );

    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_message_with_no_session_cannot_be_answered_on_one() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.backend());

    let refused = dispatch
        .answer(&InboundMessage {
            channel_id: "c1".into(),
            text: "hello".into(),
            ..Default::default()
        })
        .await;

    assert!(matches!(refused, Err(Error::Configuration(_))));
    assert!(server.seen().is_empty());
}

#[tokio::test]
async fn a_message_a_session_already_holds_gets_no_agent_of_its_own() {
    let server = Server::start().await;
    let dispatch = Dispatch::new(server.client());
    let client = server.client();

    let refused = dispatch
        .get_or_create_agent(
            &InboundMessage {
                channel_id: "c1".into(),
                session_id: "s1".into(),
                ..Default::default()
            },
            || async move { Ok(Agent::new("support").client(client)) },
        )
        .await;

    let Err(Error::Configuration(reason)) = refused else {
        panic!("a message with a session got an agent");
    };
    assert!(reason.contains("answer"), "{reason}");
    assert!(server.seen().is_empty());
}

/// A worker hosting `pay`, which holds itself through interruptions, `slow`, which may be
/// interrupted, and `fast`; ready and declared, on the socket returned.
async fn hosting_payments(
    server: &Server,
) -> (
    Dispatch,
    tokio::task::JoinHandle<vision_agents::Result<()>>,
    support::Accepted,
    serde_json::Value,
) {
    let client = server.client();
    client
        .tools()
        .register_with_tool_call_context(
            types::SessionTool {
                name: "pay".into(),
                description: "Pays".into(),
                approval: Some(types::SessionToolApproval {
                    title: "Pay {amount}?".into(),
                    ..Default::default()
                }),
                parameters: json!({"type": "object", "properties": {"amount": {"type": "number"}}})
                    .as_object()
                    .unwrap()
                    .clone(),
                ..Default::default()
            },
            |tool_call_context: ToolCallContext, _| async move {
                tool_call_context.disallow_interruptions().await?;
                tokio::time::sleep(Duration::from_millis(200)).await;
                Ok::<_, Error>(format!("paid for {}", tool_call_context.session_id))
            },
        )
        .unwrap();
    client
        .tools()
        .register_with_tool_call_context(
            types::SessionTool {
                name: "slow".into(),
                description: "Takes a while".into(),
                interruptible: Some(true),
                timeout_ms: Some(30000),
                ..Default::default()
            },
            |_, _| async {
                tokio::time::sleep(Duration::from_secs(30)).await;
                Ok::<_, String>("done")
            },
        )
        .unwrap();
    client
        .tools()
        .register("fast", "Does not", json!({}), |_| async {
            Ok::<_, String>("done")
        });
    let dispatch = Dispatch::new(server.client());
    dispatch.host(&client, None);
    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "ready", "worker_id": "w-1"}))
        .await;
    let declared = socket.expect("host_tools").await;
    (dispatch, running, socket, declared)
}

#[tokio::test]
async fn a_hosted_function_is_declared_with_only_the_policies_it_sets() {
    let server = Server::start().await;
    let (dispatch, running, _socket, declared) = hosting_payments(&server).await;

    let tools = declared["tools"].as_array().unwrap();
    let by_name = |name: &str| {
        tools
            .iter()
            .find(|tool| tool["name"] == name)
            .unwrap()
            .clone()
    };
    assert_eq!(
        by_name("pay")["approval"],
        json!({"title": "Pay {amount}?"})
    );
    assert_eq!(by_name("pay").get("interruptible"), None);
    assert_eq!(by_name("slow")["interruptible"], true);
    assert_eq!(by_name("slow")["timeout_ms"], 30000);
    assert_eq!(
        by_name("fast"),
        json!({"name": "fast", "description": "Does not", "parameters": {}})
    );

    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_hosted_call_cancelled_by_an_interruption_is_not_answered() {
    let server = Server::start().await;
    let (dispatch, running, mut socket, _) = hosting_payments(&server).await;

    socket
        .send(json!({"type": "tool_call", "id": "c1", "session_id": "s1", "name": "slow", "arguments": "{}"}))
        .await;
    socket
        .send(json!({"type": "tool_call", "id": "c1", "session_id": "s2", "name": "fast", "arguments": "{}", "run": false}))
        .await;
    // Ids are only unique within a session: this names a call that is not running.
    socket
        .send(json!({"type": "tool_cancel", "id": "c1", "session_id": "s3"}))
        .await;
    socket
        .send(json!({"type": "tool_cancel", "id": "c1", "session_id": "s1"}))
        .await;
    socket
        .send(json!({"type": "tool_call", "id": "c2", "session_id": "s1", "name": "fast", "arguments": "{}"}))
        .await;

    assert_eq!(
        socket.expect("tool_result").await,
        json!({"type": "tool_result", "tool_call_id": "c2", "id": "c2", "output": "done"})
    );
    dispatch.stop();
    // Stopping waits for work in flight, so a call left running would answer here.
    running.await.unwrap().unwrap();
    assert_eq!(socket.next().await, None);
}

#[tokio::test]
async fn a_hosted_calls_updates_reach_the_router_before_its_result() {
    let server = Server::start().await;
    let client = server.client();
    client
        .tools()
        .register_with_tool_call_context(
            types::SessionTool {
                name: "search_flights".into(),
                description: "Searches".into(),
                ..Default::default()
            },
            |tool_call_context: ToolCallContext, _| async move {
                tool_call_context.update("Comparing 40 flights").await?;
                tool_call_context
                    .send_update(ToolCallUpdate {
                        title: Some("Booking the cheapest".into()),
                        custom: json!({"cheapest": 129}).as_object().cloned(),
                    })
                    .await?;
                tool_call_context
                    .send_update(ToolCallUpdate {
                        custom: json!({"seat": "12A"}).as_object().cloned(),
                        ..Default::default()
                    })
                    .await?;
                Ok::<_, Error>("found 3")
            },
        )
        .unwrap();
    let dispatch = Dispatch::new(server.client());
    dispatch.host(&client, None);
    let running = {
        let dispatch = dispatch.clone();
        tokio::spawn(async move { dispatch.run().await })
    };
    let mut socket = server.accept().await;
    socket
        .send(json!({"type": "ready", "worker_id": "w-1"}))
        .await;
    socket.expect("host_tools").await;

    socket
        .send(json!({"type": "tool_call", "id": "c1", "session_id": "s1", "name": "search_flights", "arguments": "{}"}))
        .await;

    assert_eq!(
        socket.expect("tool_update").await,
        json!({"type": "tool_update", "tool_call_id": "c1", "text": "Comparing 40 flights"})
    );
    assert_eq!(
        socket.expect("tool_update").await,
        json!({"type": "tool_update", "tool_call_id": "c1", "text": "Booking the cheapest", "custom": {"cheapest": 129}})
    );
    assert_eq!(
        socket.expect("tool_update").await,
        json!({"type": "tool_update", "tool_call_id": "c1", "custom": {"seat": "12A"}})
    );
    assert_eq!(socket.expect("tool_result").await["output"], "found 3");
    dispatch.stop();
    running.await.unwrap().unwrap();
}

#[tokio::test]
async fn a_hosted_call_held_through_interruptions_is_answered() {
    let server = Server::start().await;
    let (dispatch, running, mut socket, _) = hosting_payments(&server).await;

    socket
        .send(json!({"type": "tool_call", "id": "c1", "session_id": "s1", "name": "pay", "arguments": "{}"}))
        .await;
    assert_eq!(
        socket.expect("tool_hold").await,
        json!({"type": "tool_hold", "tool_call_id": "c1"})
    );
    socket
        .send(json!({"type": "tool_held", "id": "c1", "session_id": "s1"}))
        .await;
    socket
        .send(json!({"type": "tool_cancel", "id": "c1", "session_id": "s1"}))
        .await;

    assert_eq!(
        socket.expect("tool_result").await,
        json!({"type": "tool_result", "tool_call_id": "c1", "id": "c1", "output": "paid for s1"})
    );
    dispatch.stop();
    running.await.unwrap().unwrap();
}
