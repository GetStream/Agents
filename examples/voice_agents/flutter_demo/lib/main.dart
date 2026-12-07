// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_core_flutter/core.dart';

import 'chat_view.dart';
import 'demo.dart';
import 'notice.dart';
import 'voice_view.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  StreamAgentsFlutter.ensureInitialized();
  runApp(const FlutterDemoApp());
}

class FlutterDemoApp extends StatelessWidget {
  const FlutterDemoApp({super.key});

  // Stream's blue while the agent is talking or idle, and red while the person is talking.
  static const _voiceTheme = AgentVoiceTheme(
    agentColors: [Color(0xFF005FFF)],
    userColors: [Color(0xFFFF2626)],
  );

  @override
  Widget build(BuildContext context) {
    // Stream's design system, which Stream's AI components are built on: its colors, text
    // styles and icons, in light and dark.
    final light = StreamTheme.light();
    final dark = StreamTheme.dark();
    return MaterialApp(
      title: 'Larkspur support',
      theme: ThemeData(
        brightness: Brightness.light,
        scaffoldBackgroundColor: light.colorScheme.backgroundApp,
        extensions: [light, _voiceTheme],
      ),
      darkTheme: ThemeData(
        brightness: Brightness.dark,
        scaffoldBackgroundColor: dark.colorScheme.backgroundApp,
        extensions: [dark, _voiceTheme],
      ),
      home: const HomePage(),
    );
  }
}

/// The app's home: a Chat tab to write to the agent and a Voice tab to talk to it.
///
/// There is no agent picker. Reading the configs is server-side only, so a device cannot ask
/// which agents exist; it is told which one it talks to, the way a real app would be, in
/// [Demo.agentName].
class HomePage extends StatefulWidget {
  const HomePage({super.key});

  @override
  State<HomePage> createState() => _HomePageState();
}

class _HomePageState extends State<HomePage> {
  var _tab = 0;
  var _voiceStyle = AgentVoiceStyle.orb;

  // Whether the Chat tab holds an incognito conversation. Switching starts a new one.
  var _incognito = false;

  void _pickStyle() => showStreamSheet<void>(
    context: context,
    isDismissible: true,
    builder: (context, _) => VoiceStyleSheet(
      style: _voiceStyle,
      onChanged: (style) {
        setState(() => _voiceStyle = style);
        Navigator.pop(context);
      },
    ),
  );

  @override
  Widget build(BuildContext context) {
    if (Demo.streamApiKey.isEmpty) {
      return Scaffold(
        appBar: StreamAppBar(title: const Text('Larkspur support')),
        body: Center(
          child: Notice(
            icon: context.streamIcons.lock,
            title: 'No Stream key yet',
            message: "Run with --dart-define=STREAM_API_KEY=<the router's STREAM_API_KEY>.",
          ),
        ),
      );
    }
    return Scaffold(
      appBar: StreamAppBar(
        title: const Text('Larkspur support'),
        trailing: _tab == 1
            ? StreamButton.icon(
                style: .secondary,
                type: .ghost,
                tooltip: 'Voice style',
                onPressed: _pickStyle,
                icon: Icon(context.streamIcons.slidersFill),
              )
            : StreamButton.icon(
                style: .secondary,
                type: _incognito ? .solid : .ghost,
                tooltip: _incognito ? 'Leave incognito' : 'New incognito chat',
                onPressed: () => setState(() => _incognito = !_incognito),
                icon: Icon(_incognito ? context.streamIcons.lock : context.streamIcons.unlock),
              ),
      ),
      // Both tabs stay alive, so a call carries on while the Chat tab is shown.
      body: IndexedStack(
        index: _tab,
        sizing: StackFit.expand,
        children: [
          ChatView(key: ValueKey(_incognito), incognito: _incognito),
          VoiceView(style: _voiceStyle),
        ],
      ),
      bottomNavigationBar: StreamBottomNavBar(
        currentIndex: _tab,
        onTap: (tab) => setState(() => _tab = tab),
        items: [
          StreamBottomNavBarItem(
            icon: Icon(context.streamIcons.messageBubble),
            selectedIcon: Icon(context.streamIcons.messageBubbleFill),
            label: 'Chat',
          ),
          StreamBottomNavBarItem(
            icon: Icon(context.streamIcons.voice),
            selectedIcon: Icon(context.streamIcons.voiceFill),
            label: 'Voice',
          ),
        ],
      ),
    );
  }
}
