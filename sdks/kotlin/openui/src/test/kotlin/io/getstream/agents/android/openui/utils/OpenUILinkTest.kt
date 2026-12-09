package io.getstream.agents.android.openui.utils

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

internal class OpenUILinkTest {

    @Test
    fun `web and email links open`() {
        assertTrue(OpenUILink.isOpenable("https://getstream.io/chat"))
        assertTrue(OpenUILink.isOpenable("HTTP://example.com"))
        assertTrue(OpenUILink.isOpenable("mailto:support@getstream.io"))
    }

    @Test
    fun `links to other apps, scripts and phone numbers don't open`() {
        assertFalse(OpenUILink.isOpenable("javascript:alert(1)"))
        assertFalse(OpenUILink.isOpenable("tel:+15550100"))
        assertFalse(OpenUILink.isOpenable("intent://scan/#Intent;scheme=zxing;end"))
        assertFalse(OpenUILink.isOpenable("file:///data/data/app/secret"))
        assertFalse(OpenUILink.isOpenable("/relative/path"))
        assertFalse(OpenUILink.isOpenable(""))
        assertFalse(OpenUILink.isOpenable(null))
    }

    @Test
    fun `links with spaces or control characters don't open`() {
        assertFalse(OpenUILink.isOpenable("https://example.com/a b"))
        assertFalse(OpenUILink.isOpenable("https://example.com/\u0000"))
    }

    @Test
    fun `a host handler gets any well-formed link`() {
        assertTrue(OpenUILink.isWellFormed("tel:+15550100"))
        assertTrue(OpenUILink.isWellFormed("geo:0,0?q=Amsterdam"))
        assertTrue(OpenUILink.isWellFormed("https://getstream.io"))
        assertFalse(OpenUILink.isWellFormed("/relative/path"))
        assertFalse(OpenUILink.isWellFormed("1tel:123"))
        assertFalse(OpenUILink.isWellFormed("tel:+1 555"))
        assertFalse(OpenUILink.isWellFormed(null))
    }
}
