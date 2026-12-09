type Format = typeof import("../src/internal/format");

const loadFormat = () => {
  let format: Format | undefined;
  jest.isolateModules(() => {
    format = require("../src/internal/format");
  });
  return format as Format;
};

describe("formatCallDuration", () => {
  const NumberFormat = Intl.NumberFormat;
  afterEach(() => {
    Intl.NumberFormat = NumberFormat;
  });

  it("writes narrow units", () => {
    const { formatCallDuration, formatMinutesAndSeconds } = loadFormat();
    expect(formatCallDuration(0.42)).toBe("0.4s");
    expect(formatCallDuration(65)).toBe("1m 5s");
    expect(formatMinutesAndSeconds(120)).toBe("2m");
  });

  it("writes the same where Intl ignores the narrow width, as Hermes on iOS does", () => {
    Intl.NumberFormat = function () {
      return { format: (value: number) => `${value} sec` };
    } as unknown as typeof Intl.NumberFormat;
    const { formatCallDuration, formatMinutesAndSeconds } = loadFormat();
    expect(formatCallDuration(0.42)).toBe("0.4s");
    expect(formatCallDuration(65)).toBe("1m 5s");
    expect(formatMinutesAndSeconds(7)).toBe("7s");
  });
});
