<?php

declare(strict_types=1);

namespace GetStream\VisionAgents\Tests\Unit;

use GetStream\VisionAgents\Worker\ToolCallStats;
use PHPUnit\Framework\TestCase;

final class ToolCallStatsTest extends TestCase
{
    public function testNothingIsSummedUpBeforeACallOrTwiceForTheSameCalls(): void
    {
        $stats = new ToolCallStats();
        self::assertNull($stats->summary());

        $stats->add(42.4, false);
        self::assertSame('so far handled 1 tool call: 42 ms average, 42 ms p99, 100% success rate, 0 errors', $stats->summary());
        self::assertNull($stats->summary());
    }

    public function testDurationsReadInTheUnitThatSuitsThem(): void
    {
        $stats = new ToolCallStats();
        $stats->add(3.44, true);
        $stats->add(3.44, false);
        self::assertSame('so far handled 2 tool calls: 3.4 ms average, 3.4 ms p99, 50% success rate, 1 error', $stats->summary());

        $stats->add(3600.0, false);
        self::assertSame('so far handled 3 tool calls: 1.2 s average, 3.6 s p99, 66.6% success rate, 1 error', $stats->summary());
    }

    public function testOneFailureInAThousandNeverReadsAsEveryCallSucceeding(): void
    {
        $stats = new ToolCallStats();
        for ($call = 0; $call < 1001; $call++) {
            $stats->add(20.0, $call === 0);
        }
        self::assertSame('so far handled 1001 tool calls: 20 ms average, 20 ms p99, 99.9% success rate, 1 error', $stats->summary());
    }

    public function testP99IsOverTheLatestThousandCalls(): void
    {
        $stats = new ToolCallStats();
        $stats->add(5000.0, false);
        for ($call = 0; $call < 1000; $call++) {
            $stats->add(20.0, false);
        }
        // The slow call still weighs on the average, but has left the p99's window.
        self::assertSame('so far handled 1001 tool calls: 25 ms average, 20 ms p99, 100% success rate, 0 errors', $stats->summary());
    }
}
