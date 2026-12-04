<?php

declare(strict_types=1);

namespace GetStream\VisionAgents\Tests\Support;

use Psr\Log\AbstractLogger;

/**
 * A logger that keeps what it was told, as `level: message` lines.
 */
final class Lines extends AbstractLogger
{
    /** @var list<string> */
    public array $lines = [];

    /**
     * @param mixed $level
     * @param array<mixed> $context
     */
    public function log($level, string|\Stringable $message, array $context = []): void
    {
        $this->lines[] = (is_string($level) ? $level : 'unknown') . ': ' . $message;
    }
}
