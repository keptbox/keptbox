package androidx.biometric;

import androidx.fragment.app.Fragment;
import androidx.fragment.app.FragmentActivity;
import androidx.fragment.app.FragmentManager;
import androidx.lifecycle.ViewModelProvider;

/**
 * The library remembers that a question is on the screen until it was answered, and until then drops every further one
 * without a word. A question that went away without an answer, as when the phone's own interface closed it, left nothing to
 * open the vault with until the app was closed. And one asked while the fragment of the one before was still being taken away
 * went with it. In this package because the library offers no way to say it.
 */
public final class QuestionReset {
    private QuestionReset() {}

    public static void forget(FragmentActivity activity) {
        BiometricViewModel model = new ViewModelProvider(activity).get(BiometricViewModel.class);
        FragmentManager fragments = activity.getSupportFragmentManager();
        Fragment shown = fragments.findFragmentByTag("androidx.biometric.BiometricFragment");
        model.setAwaitingResult(false); // what the old one still says is for nobody
        if (model.isPromptShowing() && shown instanceof BiometricFragment) ((BiometricFragment) shown).dismiss();
        model.setPromptShowing(false);
        try {
            fragments.executePendingTransactions();
        } catch (IllegalStateException e) {
            // It is at it just now.
        }
    }
}
