package app.keptbox.folders;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import io.flutter.plugin.common.MethodChannel;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import org.junit.Test;

/** Each question for a folder is answered once: one that was never heard held up its page for good (2026-12-29). */
public class PickTurnTest {
    private static final class Heard implements MethodChannel.Result {
        final List<Object> answers = new ArrayList<>();

        @Override
        public void success(Object result) {
            answers.add(result);
        }

        @Override
        public void error(String code, String message, Object details) {
            answers.add(code);
        }

        @Override
        public void notImplemented() {
            answers.add("not implemented");
        }
    }

    private final FoldersPlugin plugin = new FoldersPlugin();

    @Test
    public void oneAskedOverAnotherAnswersThatOneFirst() {
        Heard first = new Heard(), second = new Heard();
        plugin.waits(first, null);
        plugin.waits(second, null); // the button was pressed twice
        assertEquals("nothing was picked", Collections.singletonList(null), first.answers);
        assertTrue(plugin.onActivityResult(FoldersPlugin.PICK, 0, null));
        assertEquals(Collections.singletonList(null), second.answers);
        assertFalse("the one under it has nobody waiting", plugin.onActivityResult(FoldersPlugin.PICK, 0, null));
        assertEquals(1, first.answers.size());
        assertEquals(1, second.answers.size());
    }

    @Test
    public void eachIsAnsweredInItsOwnWay() {
        Heard delete = new Heard(), pick = new Heard();
        plugin.waits(delete, "content://a/tree/b");
        plugin.waits(pick, null);
        assertEquals("not allowed", Arrays.<Object>asList(false), delete.answers);
        assertTrue(plugin.onActivityResult(FoldersPlugin.PICK, 0, null));
        assertEquals("a folder that was not picked, not a permission that was not given", Collections.singletonList(null), pick.answers);
    }
}
