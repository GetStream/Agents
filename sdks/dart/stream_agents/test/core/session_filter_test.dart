import 'package:stream_agents/src/core/core.dart';
import 'package:test/test.dart';

void main() {
  group('SessionFilter', () {
    // Built from values known only at run time, so no two are the same constant.
    SessionFilter build(String project, String agent) => SessionFilter.and([
      SessionFilter.projectIdIn([project, 'b']),
      SessionFilter.or([SessionFilter.projectId(project), SessionFilter.agent(agent)]),
    ]);

    test('filters built from the same conditions are equal', () {
      expect(build('a', 'docs'), build('a', 'docs'));
      expect(build('a', 'docs').hashCode, build('a', 'docs').hashCode);
    });

    test('filters naming another agent are not equal', () {
      expect(build('a', 'docs'), isNot(build('a', 'billing')));
    });

    test('an and is not equal to an or of the same conditions', () {
      const conditions = [SessionFilter.projectId('a'), SessionFilter.projectId('b')];

      expect(const SessionFilter.and(conditions), isNot(const SessionFilter.or(conditions)));
    });
  });
}
