// Minimal pure-Dart example for stream_agents_core.
//
// Run with:
//   dart run -DSTREAM_API_KEY=<key> -DSTREAM_TOKEN=<token> example/example.dart
import 'package:stream_agents_core/stream_agents_core.dart';

Future<void> main() async {
  const apiKey = String.fromEnvironment('STREAM_API_KEY', defaultValue: 'your_api_key');
  const token = String.fromEnvironment('STREAM_TOKEN', defaultValue: 'your_agent_token');

  final agents = StreamAgents(
    apiKey: apiKey,
    user: const StreamUser(id: 'demo-user', name: 'Demo User'),
    token: () => Future.value(token),
  );

  try {
    final session = await agents.agent('support').chat();
    await session.responses.create('What are your opening hours?');

    await for (final conversation in session.conversation.stream) {
      final latest = conversation.turns.lastOrNull;
      if (latest != null && latest.speaker.isAgent && latest.isDone) {
        print(latest.text);
        break;
      }
      if (conversation.state is Ended) break;
    }

    await session.close();
  } finally {
    await agents.dispose();
  }
}
