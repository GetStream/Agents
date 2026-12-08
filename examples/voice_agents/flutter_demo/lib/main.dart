// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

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
  static const _voiceTheme = VoiceTheme(
    agentColors: [Color(0xFF005FFF)],
    userColors: [Color(0xFFFF2626)],
  );

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'Larkspur support',
      theme: StreamAgentsThemeData.light().toVoiceThemeData(
        voiceTheme: _voiceTheme,
      ),
      darkTheme: StreamAgentsThemeData.dark().toVoiceThemeData(
        voiceTheme: _voiceTheme,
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
  var _voiceStyle = VoiceVisual.glow;

  // Whether the Chat tab holds an incognito conversation. Switching starts a new one.
  var _incognito = false;

  void _pickStyle() => showModalBottomSheet<void>(
    context: context,
    showDragHandle: true,
    builder: (sheetContext) => VoiceStyleSheet(
      style: _voiceStyle,
      onChanged: (style) {
        setState(() => _voiceStyle = style);
        Navigator.pop(sheetContext);
      },
    ),
  );

  @override
  Widget build(BuildContext context) {
    if (Demo.streamApiKey.isEmpty) {
      return Scaffold(
        appBar: AppBar(title: const Text('Larkspur support')),
        body: const Center(
          child: Notice(
            icon: Icons.lock_outline_rounded,
            title: 'No Stream key yet',
            message:
                "Run with --dart-define=STREAM_API_KEY=<the router's STREAM_API_KEY>.",
          ),
        ),
      );
    }
    return Scaffold(
      appBar: AppBar(
        title: const Text('Larkspur support'),
        actions: [
          if (_tab == 1)
            IconButton(
              tooltip: 'Voice style',
              onPressed: _pickStyle,
              icon: const Icon(Icons.tune_rounded),
            )
          else
            IconButton(
              tooltip: _incognito ? 'Leave incognito' : 'New incognito chat',
              isSelected: _incognito,
              onPressed: () => setState(() => _incognito = !_incognito),
              icon: Icon(
                _incognito ? Icons.lock_rounded : Icons.lock_open_rounded,
              ),
            ),
        ],
      ),
      // Both tabs stay alive, so a call carries on while the Chat tab is shown.
      body: IndexedStack(
        index: _tab,
        sizing: StackFit.expand,
        children: [
          ChatView(key: ValueKey(_incognito), incognito: _incognito),
          DemoVoiceView(style: _voiceStyle),
        ],
      ),
      bottomNavigationBar: NavigationBar(
        selectedIndex: _tab,
        onDestinationSelected: (tab) => setState(() => _tab = tab),
        destinations: const [
          NavigationDestination(
            icon: Icon(Icons.chat_bubble_outline_rounded),
            selectedIcon: Icon(Icons.chat_bubble_rounded),
            label: 'Chat',
          ),
          NavigationDestination(
            icon: Icon(Icons.graphic_eq_rounded),
            selectedIcon: Icon(Icons.mic_rounded),
            label: 'Voice',
          ),
        ],
      ),
    );
  }
}
