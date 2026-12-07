// Chat and voice with a Stream agent. Pass --dart-define=STREAM_API_KEY=<key>
// and --dart-define=STREAM_TOKEN=<token> (or fetch the token from your backend).
import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  StreamAgentsFlutter.ensureInitialized();
  runApp(
    MaterialApp(
      theme: StreamAgentsThemeData.light().toThemeData(),
      darkTheme: StreamAgentsThemeData.dark().toThemeData(),
      home: const Example(),
    ),
  );
}

class Example extends StatefulWidget {
  const Example({super.key});

  @override
  State<Example> createState() => _ExampleState();
}

class _ExampleState extends State<Example> {
  late final _agents = StreamAgents(
    apiKey: const String.fromEnvironment('STREAM_API_KEY'),
    user: const StreamUser(id: 'demo-caller'),
    token: () async => const String.fromEnvironment('STREAM_TOKEN'),
  );
  late final _session = AISessionController(agents: _agents);

  void _openVoice() {
    unawaited(_session.voice.start());
    unawaited(
      Navigator.of(context)
          .push<void>(
            MaterialPageRoute(
              builder: (route) => Scaffold(
                body: AgentVoiceView(voice: _session.voice, onClose: () => Navigator.pop(route)),
              ),
            ),
          )
          .whenComplete(_session.voice.leave),
    );
  }

  @override
  void dispose() {
    unawaited(_session.close().whenComplete(_agents.dispose));
    _session.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Stream Agents')),
    body: AgentChatView(
      controller: _session,
      starters: const ['Where is order A-1042?'],
      onVoicePressed: _openVoice,
    ),
  );
}
