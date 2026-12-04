<?php

declare(strict_types=1);

namespace GetStream\VisionAgents\Worker;

/**
 * How the hosted calls answered so far went, for the log.
 *
 * @internal
 */
final class ToolCallStats
{
    private const int TIMINGS_KEPT = 1000;

    private int $handled = 0;
    private int $errors = 0;
    private float $totalMs = 0.0;
    /** @var array<int, float> the latest `TIMINGS_KEPT` durations, oldest overwritten first */
    private array $recentMs = [];
    private int $oldest = 0;
    /** `handled` when the last summary was written, so a quiet worker repeats nothing. */
    private int $summarized = 0;

    public function add(float $ms, bool $failed): void
    {
        $this->handled++;
        $this->totalMs += $ms;
        if ($failed) {
            $this->errors++;
        }
        if (count($this->recentMs) < self::TIMINGS_KEPT) {
            $this->recentMs[] = $ms;
        } else {
            $this->recentMs[$this->oldest] = $ms;
            $this->oldest = ($this->oldest + 1) % self::TIMINGS_KEPT;
        }
    }

    /**
     * One line on every call so far, or null when none arrived since the last one.
     */
    public function summary(): ?string
    {
        if ($this->handled === $this->summarized) {
            return null;
        }
        $this->summarized = $this->handled;
        $sorted = $this->recentMs;
        sort($sorted);
        $p99 = $sorted[(int) ceil(count($sorted) * 0.99) - 1] ?? 0.0;
        // Rounded down, so a worker with one failure in a thousand never reads 100%.
        $success = floor((($this->handled - $this->errors) / $this->handled) * 1000) / 10;
        return 'so far handled ' . self::counted($this->handled, 'tool call') . ': '
            . self::duration($this->totalMs / $this->handled) . ' average, ' . self::duration($p99) . ' p99, '
            . self::number($success) . '% success rate, ' . self::counted($this->errors, 'error');
    }

    private static function counted(int $count, string $noun): string
    {
        return "{$count} {$noun}" . ($count === 1 ? '' : 's');
    }

    private static function duration(float $ms): string
    {
        if ($ms >= 1000) {
            return number_format($ms / 1000, 1, '.', '') . ' s';
        }
        return $ms < 10 ? number_format($ms, 1, '.', '') . ' ms' : number_format($ms, 0, '.', '') . ' ms';
    }

    /** One decimal at most, and none when it is zero: `50`, `99.9`. */
    private static function number(float $value): string
    {
        $fixed = number_format($value, 1, '.', '');
        return str_ends_with($fixed, '.0') ? substr($fixed, 0, -2) : $fixed;
    }
}
