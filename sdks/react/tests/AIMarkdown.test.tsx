import { describe, expect, it } from "vitest";

import {
  AIMarkdown,
  type AIMarkdownCodeBlockProps,
  AIMarkdownImageUrlProvider,
  aiUIPublicMediaURL,
  StreamingMessageView,
} from "../src/index.js";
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

  it.each(["valueOf", "constructor", "toString", "hasOwnProperty", "__proto__"])(
    "shows a block in a language named %s, as every object's keys are, as code",
    (language) => {
      const { container } = render(
        <>
          <AIMarkdown>{fence(language, "1 + 1")}</AIMarkdown>
          <AIMarkdown codeBlocks={{ weather: () => null }}>{fence(language, "1 + 1")}</AIMarkdown>
        </>,
      );

      const blocks = [...container.querySelectorAll("pre")];
      expect(blocks).toHaveLength(2);
      blocks.forEach((block) => expect(block.textContent).toContain("1 + 1"));
    },
  );

  it("shows the agent's images as links to them by default, loading none", () => {
    const { container } = render(
      <AIMarkdown>{"![a cat](https://evil.example/cat.png?q=secret) and ![](https://img.example/x.png)"}</AIMarkdown>,
    );

    expect(container.querySelector("img")).toBeNull();
    const [cat, unnamed] = [...container.querySelectorAll("a")];
    expect(cat?.textContent).toBe("Image: a cat");
    expect(cat?.getAttribute("href")).toBe("https://evil.example/cat.png?q=secret");
    expect(cat?.target).toBe("_blank");
    expect(cat?.rel).toBe("noopener noreferrer");
    expect(unnamed?.textContent).toBe("Image: img.example");
  });

  it("loads the images the app allows, over https only, and shows the others as links", () => {
    const allowed = (url: URL) => (url.hostname === "img.example" ? url : null);
    const markdown = "![ok](https://img.example/a.png) ![plain](http://img.example/b.png) ![other](https://evil.example/c.png)";
    const { container } = render(<AIMarkdown imageUrl={allowed}>{markdown}</AIMarkdown>);

    const images = [...container.querySelectorAll("img")];
    expect(images.map((image) => image.getAttribute("src"))).toEqual(["https://img.example/a.png"]);
    expect(images[0]?.alt).toBe("ok");
    expect(images[0]?.getAttribute("referrerpolicy")).toBe("no-referrer");
    expect([...container.querySelectorAll("a")].map((link) => link.textContent)).toEqual(["Image: plain", "Image: other"]);
  });

  it("loads images as the nearest provider allows, in a reply and in a prop over it", () => {
    const { container } = render(
      <AIMarkdownImageUrlProvider imageUrl={aiUIPublicMediaURL}>
        <StreamingMessageView text="![a](https://img.example/a.png)" />
        <AIMarkdown imageUrl={() => null}>{"![b](https://img.example/b.png)"}</AIMarkdown>
      </AIMarkdownImageUrlProvider>,
    );

    expect([...container.querySelectorAll("img")].map((image) => image.getAttribute("src"))).toEqual(["https://img.example/a.png"]);
    expect(container.querySelector("a")?.textContent).toBe("Image: b");
  });

  it.each([
    ["javascript:", "![x](javascript:alert(1))"],
    ["data:", "![x](data:image/png;base64,AAAA)"],
    ["a decision of the app's that isn't a web URL", "![x](https://img.example/a.png)"],
  ])("never makes a %s image an image or a link", (_, markdown) => {
    const { container } = render(<AIMarkdown imageUrl={() => "javascript:alert(1)"}>{markdown}</AIMarkdown>);

    expect(container.querySelector("img")).toBeNull();
    expect(container.innerHTML).not.toContain("javascript:");
    expect(container.innerHTML).not.toContain("data:");
    expect(container.textContent).toContain("Image");
  });

  it("shows an image inside a link as words, leaving the link the only one", () => {
    const { container } = render(<AIMarkdown>{"[![logo](https://img.example/logo.png)](https://stream.io)"}</AIMarkdown>);

    const links = [...container.querySelectorAll("a")];
    expect(links).toHaveLength(1);
    expect(links[0]?.getAttribute("href")).toBe("https://stream.io");
    expect(links[0]?.textContent).toBe("Image: logo");
  });

  it("renders GitHub's flavor: tables, task lists and strikethrough", () => {
    const { container } = render(<AIMarkdown>{"| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] done\n\n~~old~~"}</AIMarkdown>);

    expect(container.querySelectorAll("table td")).toHaveLength(2);
    expect(container.querySelector('input[type="checkbox"]')).toHaveProperty("checked", true);
    expect(container.querySelector("del")?.textContent).toBe("old");
  });
});
