package app.keptbox.folders;

/**
 * Whom the keep-alive service of this process is for (BackupRunService): the app's own run going on, or the hand-over
 * to Android after the app was closed in the middle. Decides only; BackupRun starts and stops the service. A service
 * that nothing ends keeps "Getting the backup ready" in the notifications for ever (the owner, 2026-12-20).
 */
final class RunKeep {
    private String going; // the app's own run that it is kept for; null in a hand-over or when it is not wanted

    /** A run begins. True: keep the service for it (after a moment). */
    synchronized boolean begins(String token, boolean onScreen) {
        if (!onScreen) return false;
        going = token;
        return true;
    }

    /** Whether the service is still wanted for this run, a moment after it began. */
    synchronized boolean still(String token) {
        return token != null && token.equals(going);
    }

    /**
     * A run ends. [current]: it is the run Android's side has written down (or a null token: whichever). True: stop
     * the service. A run that was taken over still ends what it was kept for, never a later run's.
     */
    synchronized boolean ends(String token, boolean current) {
        if (!current && (token == null || !token.equals(going))) return false;
        going = null;
        return true;
    }

    /** The app was closed in the middle of its own run: the service stays until the run that goes on ends or dies. */
    synchronized void handsOver() {
        going = null;
    }

    /**
     * The engine of a run is gone with the run. True: stop the service. Its own run's death ends it; a run in the
     * background, which never needs it, ends a hand-over, but not an own run of the app that goes on.
     */
    synchronized boolean died(String token, boolean onScreen) {
        if (token != null && token.equals(going)) {
            going = null;
            return true;
        }
        return !onScreen && going == null;
    }

    /** Whether an own run of the app goes on in this process. */
    synchronized boolean ownRun() {
        return going != null;
    }
}
