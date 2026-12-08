import { describe, expect, it } from "vitest";

import { AIMarkdown, type AIMarkdownCodeBlockProps } from "../src/index.js";
import { render, waitFor } from "./render.js";

const fence = (language: string, body: string) => `\`\`\`${language}\n${body}\n\`\`\``;

const barChart = JSON.stringify({ type: "bar", data: { labels: ["a", "b", "c"], datasets: [{ label: "Fares", data: [1, 2, 3] }] } });

describe("AIMarkdown", () => {
  it("renders inline code as inline code, without the highlighter", () => {
    const { container } = render(<AIMarkdown>{"run `yarn build` now"}</AIMarkdown>);

    expect(container.querySelector("code.str-agents__code")?.textContent).toBe("yarn build");
    expect(container.querySelector("pre")).toBeNull();
  });

  it("renders a fenced block without a language as block code, not inline code", () => {
    const { container } = render(<AIMarkdown>{fence("", "plain text")}</AIMarkdown>);

    expect(container.querySelector("pre.str-agents__syntax-highlighter-pre > code")?.textContent).toBe("plain text");
    expect(container.querySelector(".str-agents__code")).toBeNull();
  });

  it.each([
    ["inline code", "run `yarn build` now"],
    ["a fenced block without a language", fence("", "plain")],
    ["a fenced block with a language", fence("ts", "const a = 1;")],
  ])("does not leak react-markdown's node prop to the page for %s", (_, markdown) => {
    const { container } = render(<AIMarkdown>{markdown}</AIMarkdown>);

    expect(container.querySelector("code")).not.toBeNull();
    expect(container.querySelector("[node]")).toBeNull();
  });

  it("highlights a fenced block in a language once its highlighter loads, showing it plain meanwhile", async () => {
    const { container } = render(<AIMarkdown>{fence("ts", "const a = 1;")}</AIMarkdown>);

    expect(container.querySelector("pre code")?.textContent).toContain("const a = 1;");
    await waitFor(() => expect(container.querySelector(".linenumber, .react-syntax-highlighter-line-number")).not.toBeNull(), 5000);
    expect(container.querySelector("pre.str-agents__syntax-highlighter-pre")?.textContent).toContain("const a = 1;");
  });

  it("draws a block of a language with a view of its own with that view, handing it the code and the fallback", () => {
    const Weather = ({ data, fallback }: AIMarkdownCodeBlockProps) => (
      <figure>
        <figcaption>{data}</figcaption>
        {fallback}
      </figure>
    );
    const { container } = render(<AIMarkdown codeBlocks={{ weather: Weather }}>{fence("weather", '{"c":21}')}</AIMarkdown>);

    expect(container.querySelector("figcaption")?.textContent).toBe('{"c":21}');
    expect(container.querySelector("figure pre")?.textContent).toContain('{"c":21}');
  });

  it("keeps drawing charts when an app adds a view for another language", () => {
    const { container } = render(<AIMarkdown codeBlocks={{ weather: () => null }}>{fence("chartjs", barChart)}</AIMarkdown>);

    expect(container.textContent).toContain("Loading chart…");
  });

  it("says a chart is loading while its chunk loads", () => {
    const { container } = render(<AIMarkdown>{fence("chartjs", barChart)}</AIMarkdown>);

    expect(container.querySelector(".str-agents__chart--loading")?.textContent).toBe("Loading chart…");
  });

  it("draws a json block that holds a Chart.js config as a chart, and any other json as code", () => {
    const { container } = render(
      <>
        <AIMarkdown>{fence("json", barChart)}</AIMarkdown>
        <AIMarkdown>{fence("json", '{ "status": "ok", "items": [1, 2] }')}</AIMarkdown>
      </>,
    );

    expect(container.querySelectorAll(".str-agents__chart--loading")).toHaveLength(1);
    expect(container.querySelector("pre")?.textContent).toContain('"status"');
  });

  it("names the chart it draws for assistive technology", async () => {
    const { container } = render(<AIMarkdown>{fence("chartjs", barChart)}</AIMarkdown>);

    const canvas = await waitFor(() => {
      const found = container.querySelector(".str-agents__chart canvas");
      expect(found).not.toBeNull();
      return found!;
    }, 5000);
    expect(canvas.getAttribute("role")).toBe("img");
    expect(canvas.getAttribute("aria-label")).toBe("Chart: Fares");
  });

  it.each([
    ["invalid JSON", "{not json"],
    ["JSON that is not a chart this package draws", '{"type":"bar","data":{"datasets":"nope"}}'],
    ["a chart with a callback in it", '{"type":"bar","data":{"datasets":[{"data":[1],"backgroundColor":{"fn":"x"}}]}}'],
  ])("shows %s in a chart block as its code, with no chart", (_, body) => {
    const { container } = render(<AIMarkdown>{fence("chartjs", body)}</AIMarkdown>);

    expect(container.textContent).toContain(body);
    expect(container.textContent).not.toContain("Loading chart…");
    expect(container.querySelector(".str-agents__chart")).toBeNull();
    expect(container.querySelector("canvas")).toBeNull();
  });

  it("opens the agent's links in a new tab without an opener, and drops a javascript: link's target", () => {
    const { container } = render(<AIMarkdown>{"[docs](https://stream.io/docs) and [prize](javascript:alert(1))"}</AIMarkdown>);

    const [docs, prize] = [...container.querySelectorAll("a")];
    expect(docs?.getAttribute("href")).toBe("https://stream.io/docs");
    expect(docs?.target).toBe("_blank");
    expect(docs?.rel).toBe("noopener noreferrer");
    expect(prize?.textContent).toBe("prize");
    expect(container.innerHTML).not.toContain("javascript:");
  });

  it("renders GitHub's flavor: tables, task lists and strikethrough", () => {
    const { container } = render(<AIMarkdown>{"| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] done\n\n~~old~~"}</AIMarkdown>);

    expect(container.querySelectorAll("table td")).toHaveLength(2);
    expect(container.querySelector('input[type="checkbox"]')).toHaveProperty("checked", true);
    expect(container.querySelector("del")?.textContent).toBe("old");
  });
});
