package io.getstream.agents.android.ui

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MessageListTest {

    @Test
    fun anAttachmentOpensAsItsTypeOrAWildcardForItsKind() {
        assertEquals(
            "application/pdf",
            attachmentViewType(MessageAttachment.Kind.File, "application/pdf", scheme = "content"),
        )
        assertEquals("image/*", attachmentViewType(MessageAttachment.Kind.Image, mimeType = null, scheme = "content"))
        assertEquals("video/*", attachmentViewType(MessageAttachment.Kind.Video, mimeType = null, scheme = "file"))
        assertEquals("audio/*", attachmentViewType(MessageAttachment.Kind.Audio, mimeType = "", scheme = "content"))
        assertEquals("*/*", attachmentViewType(MessageAttachment.Kind.File, mimeType = "pdf", scheme = "content"))
    }

    @Test
    fun aWebAttachmentOpensAsALinkWithoutAType() {
        assertNull(attachmentViewType(MessageAttachment.Kind.Image, "image/png", scheme = "https"))
        assertNull(attachmentViewType(MessageAttachment.Kind.File, mimeType = null, scheme = "HTTP"))
    }
}
