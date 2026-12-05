import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:test/test.dart';

void main() {
  group('SessionFilter', () {
    // Built from values known only at run time, so no two are the same constant.
    SessionFilter build(String project, String agent) => SessionFilter.and([
      SessionFilter.projectIdIn([project, 'b']),
      SessionFilter.or([SessionFilter.projectId(project), SessionFilter.agent(agent)]),
    ]);

    test('equality and hashCode compare nested conditions and combinators deeply', () {
      expect(build('a', 'docs'), build('a', 'docs'));
      expect(build('a', 'docs').hashCode, build('a', 'docs').hashCode);
      expect(build('a', 'docs'), isNot(build('a', 'billing')));

      const conditions = [SessionFilter.projectId('a'), SessionFilter.projectId('b')];
      expect(const SessionFilter.and(conditions), isNot(const SessionFilter.or(conditions)));
    });
  });
}
