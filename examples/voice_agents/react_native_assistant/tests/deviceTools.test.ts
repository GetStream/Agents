import { ToolCallContext } from '@stream-io/stream-agents';

import { deviceTools } from '../agent/deviceTools';

const call = (id: string) => new ToolCallContext({ id });
const signal = () => new AbortController().signal;

describe('deviceTools', () => {
  it('declares the phone clock on the session, with its step title', () => {
    const tools = deviceTools();
    expect(tools.has('get_local_context')).toBe(true);
    expect(tools.declared()).toEqual([
      expect.objectContaining({
        display_title: "Checking your phone's time",
        executor: 'client',
        name: 'get_local_context',
      }),
    ]);
  });

  it("answers a call with the phone's clock", async () => {
    const output = await deviceTools().call('get_local_context', '{}', signal(), call('c1'));
    expect(JSON.parse(output as string)).toEqual(
      expect.objectContaining({ timeZone: expect.any(String), utc: expect.any(String) }),
    );
  });
});
