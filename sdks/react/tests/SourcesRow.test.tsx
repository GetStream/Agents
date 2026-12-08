import type { SourcePart } from "@stream-io/stream-agents/chat";
import { describe, expect, it } from "vitest";

import { SourcesRow } from "../src/index.js";
import { render } from "./render.js";

const source = (id: string, url: string, title = ""): SourcePart => ({ type: "source", id, title, url, citation: undefined });

describe("SourcesRow", () => {
  it("links each web page with its title and site, opening it in a new tab without an opener", () => {
    const { container } = render(<SourcesRow sources={[source("s1", "https://www.example.com/fares", "Fares")]} />);

    const link = container.querySelector("a");
    expect(link?.getAttribute("href")).toBe("https://www.example.com/fares");
    expect(link?.target).toBe("_blank");
    expect(link?.rel).toBe("noopener noreferrer");
    expect(container.querySelector(".str-agents__sources__title")?.textContent).toBe("Fares");
    expect(container.querySelector(".str-agents__sources__host")?.textContent).toBe("example.com");
  });

  it("shows a javascript: source without any link, so clicking it runs nothing", () => {
    const { container } = render(
      <SourcesRow sources={[source("s1", "javascript:alert(document.cookie)", "Click me"), source("s2", " JavaScript:alert(1)", "Me too")]} />,
    );

    expect(container.querySelectorAll("a")).toHaveLength(0);
    expect(container.innerHTML).not.toContain("javascript:");
    expect([...container.querySelectorAll(".str-agents__sources__title")].map((title) => title.textContent)).toEqual(["Click me", "Me too"]);
  });

  it("names a page without a title by its site", () => {
    const { container } = render(<SourcesRow sources={[source("s1", "https://docs.stream.io/a")]} />);

    expect(container.querySelector(".str-agents__sources__title")?.textContent).toBe("docs.stream.io");
  });

  it("renders nothing without sources", () => {
    const { container } = render(<SourcesRow sources={[]} />);

    expect(container.innerHTML).toBe("");
  });
});
