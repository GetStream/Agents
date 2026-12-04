<?php

declare(strict_types=1);

namespace GetStream\VisionAgents;

use Psr\Log\AbstractLogger;

/**
 * What a client logs to when the app names no logger: one `[stream-agents] ...` line per entry
 * on standard error, so a worker started from a terminal says what it is doing with no setup.
 *
 * `{name}` placeholders in a message are filled from its context, as PSR-3 describes.
 */
final class StderrLogger extends AbstractLogger
{
    /** @var resource|false */
    private mixed $stream;

    /**
     * @param resource|null $stream where the lines go; standard error unless given
     */
    public function __construct(mixed $stream = null)
    {
        $this->stream = $stream ?? (\defined('STDERR') ? \STDERR : fopen('php://stderr', 'w'));
    }

    /**
     * @param mixed $level
     * @param array<mixed> $context
     */
    public function log($level, string|\Stringable $message, array $context = []): void
    {
        if ($this->stream === false) {
            return;
        }
        $replace = [];
        foreach ($context as $key => $value) {
            if (is_scalar($value) || $value instanceof \Stringable) {
                $replace['{' . $key . '}'] = (string) $value;
            }
        }
        fwrite($this->stream, '[stream-agents] ' . strtr((string) $message, $replace) . "\n");
    }
}
