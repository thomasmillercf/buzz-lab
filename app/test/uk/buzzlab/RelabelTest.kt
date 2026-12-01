package uk.buzzlab

import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Changing a drive's car or phone position after it was recorded. */
class RelabelTest {
    private val hatch = JSONObject().put("id", "c1").put("name", "Hatchback").put("tyre", "205/55R16")
    private val van = JSONObject().put("id", "c2").put("name", "Van").put("tyre", "225/45R17")
    private val peugeot = JSONObject().put("id", "c3").put("name", "Peugeot").put("tyre", "")

    private fun drive() = JSONObject().put("id", "1700000000123").put("car", "c1").put("tyre", "205/55R16").put("place", "Console, loose")

    @Test
    fun `nothing picked differently changes nothing`() {
        val n = drive()
        assertFalse(relabelMeta(n, hatch, "Console, loose"))
        assertEquals(drive().toString(), n.toString())
    }

    @Test
    fun `a new car brings its own tyre size`() {
        val n = drive()
        assertTrue(relabelMeta(n, van, "Console, loose"))
        assertEquals("c2", n.getString("car"))
        assertEquals("225/45R17", n.getString("tyre"))
    }

    @Test
    fun `a car without a tyre size clears the old one`() {
        val n = drive()
        assertTrue(relabelMeta(n, peugeot, "Console, loose"))
        assertEquals("", n.getString("tyre"))
    }

    @Test
    fun `a new phone position keeps the car and tyre`() {
        val n = drive()
        assertTrue(relabelMeta(n, hatch, "Seat rail, taped"))
        assertEquals("Seat rail, taped", n.getString("place"))
        assertEquals("c1", n.getString("car"))
        assertEquals("205/55R16", n.getString("tyre"))
    }

    @Test
    fun `no cars on the phone leaves the car alone`() {
        val n = drive()
        assertFalse(relabelMeta(n, null, "Console, loose"))
        assertEquals("c1", n.getString("car"))
    }

    @Test
    fun `an old or custom position stays on the list, first`() {
        val std = placesFor("Console, loose")
        assertEquals(MainActivity.PLACES.toList(), std)
        val custom = placesFor("Glovebox")
        assertEquals("Glovebox", custom[0])
        assertEquals(MainActivity.PLACES.size + 1, custom.size)
        assertEquals(MainActivity.PLACES.toList(), placesFor(""))
    }
}
