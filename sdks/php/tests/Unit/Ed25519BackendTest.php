<?php

declare(strict_types=1);

namespace GetStream\VisionAgents\Tests\Unit;

use GetStream\VisionAgents\Backend;
use GetStream\VisionAgents\Exception\ConfigurationException;
use PHPUnit\Framework\TestCase;

final class Ed25519BackendTest extends TestCase
{
    private string $publicKey;
    private string $privateKeyPem;

    protected function setUp(): void
    {
        $seed = random_bytes(SODIUM_CRYPTO_SIGN_SEEDBYTES);
        $kp = sodium_crypto_sign_seed_keypair($seed);
        $this->publicKey = sodium_crypto_sign_publickey($kp);
        $der = "\x30\x2e\x02\x01\x00\x30\x05\x06\x03\x2b\x65\x70\x04\x22\x04\x20" . $seed;
        $this->privateKeyPem = "-----BEGIN PRIVATE KEY-----\n"
            . chunk_split(base64_encode($der), 64, "\n")
            . "-----END PRIVATE KEY-----\n";
    }

    /** @return array<string, mixed> */
    private function verifyBearer(string $authHeader): array
    {
        self::assertStringStartsWith('Bearer ', $authHeader);
        [$rawHeader, $rawPayload, $rawSig] = explode('.', substr($authHeader, 7));
        $header = json_decode(self::b64Decode($rawHeader), true, 512, JSON_THROW_ON_ERROR);
        self::assertSame('EdDSA', $header['alg']);
        $sig = self::b64Decode($rawSig);
        self::assertTrue(sodium_crypto_sign_verify_detached($sig, "{$rawHeader}.{$rawPayload}", $this->publicKey));
        return json_decode(self::b64Decode($rawPayload), true, 512, JSON_THROW_ON_ERROR);
    }

    private static function b64Decode(string $s): string
    {
        $pad = strlen($s) % 4;
        if ($pad > 0) {
            $s .= str_repeat('=', 4 - $pad);
        }
        return base64_decode(strtr($s, '-_', '+/'), true) ?: '';
    }

    public function testInvalidPrivateKeyIsRefused(): void
    {
        $this->expectException(ConfigurationException::class);
        new Backend(url: 'http://localhost:8080', privateKey: 'not-a-key');
    }

    public function testServerAndClientCredentialsAndSocketUrl(): void
    {
        $backend = new Backend(
            url: 'https://router.example.com',
            customerId: 'org-1',
            apiKey: 'pub-key',
            team: 'sales',
            usageCategories: ['support'],
            appId: 'app-1',
            privateKey: $this->privateKeyPem,
        );

        self::assertTrue($backend->serverSide());
        $headers = $backend->headers();
        self::assertArrayNotHasKey('X-Api-Key', $headers);
        self::assertArrayNotHasKey('api_key', $headers);

        $claims = $this->verifyBearer($headers['Authorization']);
        self::assertSame('org-1', $claims['customer_id']);
        self::assertSame('app-1', $claims['app_id']);
        self::assertSame('server', $claims['kind']);
        self::assertSame('sales', $claims['team']);
        self::assertSame(['support'], $claims['usage_categories']);

        $ws = $backend->socketUrl('/v1/dispatch', ['capacity' => '4']);
        self::assertStringStartsWith('wss://router.example.com/v1/dispatch?', $ws);
        parse_str((string) parse_url($ws, PHP_URL_QUERY), $params);
        self::assertSame('pub-key', $params['api_key']);
        self::assertSame('4', $params['capacity']);
    }
}
