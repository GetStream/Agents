import { Pressable, StyleSheet, Text } from 'react-native';

import type { AgentSessionStateValue } from '@stream-io/stream-agents/chat';
import { useStateStore } from '@stream-io/stream-agents/react';
import {
  DefaultSessionFooter,
  type DefaultSessionFooterProps,
} from '@stream-io/stream-agents-react-native';

import { useAppContext } from '../contexts/AppContext';

const shownOf = ({ messages, status }: AgentSessionStateValue) => ({
  asked: messages.some((message) => message.role === 'user'),
  status,
});

/**
 * What shows under the latest turn, as the SDK shows it: what the agent is working on, and why it
 * couldn't answer a question, with a way to ask again. The agent not answering the event the
 * conversation was opened about, which the SDK can't ask again, has the backend told of it again.
 * A call that asks first is asked on its step in the conversation.
 */
export const AgentNotices = (props: DefaultSessionFooterProps) => {
  const { event, retellEvent } = useAppContext();
  const { asked, status } = useStateStore(props.state.state, shownOf);
  if (!event || asked || status.kind !== 'error' || status.canRetry) {
    return <DefaultSessionFooter {...props} />;
  }
  return (
    <Pressable accessibilityRole='button' onPress={retellEvent} style={styles.failure}>
      <Text style={styles.failureText}>Crew couldn&apos;t answer that. The model may be busy.</Text>
      <Text style={styles.retryText}>Try again</Text>
    </Pressable>
  );
};

const styles = StyleSheet.create({
  failure: { alignItems: 'center', paddingBottom: 8 },
  failureText: { color: '#B00020', fontSize: 14 },
  retryText: { color: '#C8102E', fontSize: 15, fontWeight: '700', paddingTop: 2 },
});
