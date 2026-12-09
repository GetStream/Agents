/** What shows while a reply's A2UI loads, or while its first surface is being written. */
export const A2UIPlaceholder = () => (
  <div aria-busy="true" className="str-agents__a2ui str-agents__a2ui--loading">
    <div className="str-agents__a2ui__placeholder" />
  </div>
);
