package app.keptbox.folders;

/**
 * In which order the watching service comes and goes (BackupWatchService). One that was asked for has to come to the foreground
 * first: stopped before that, Android ends the whole app. It is asked for and given up from several threads, so whoever
 * asks Android holds this object meanwhile. Decides only.
 */
final class WatchTurn {
    private boolean there, coming, unwanted;

    /** Android took the wish for it. */
    synchronized void asked() {
        unwanted = false;
        coming = !there;
    }

    /** It is not wanted any more. True: end it now. False: it is on its way, and goes by itself once it is there. */
    synchronized boolean ends() {
        if (coming) {
            unwanted = true;
            return false;
        }
        there = false; // one asked for from here on is another
        return true;
    }

    /** It is there, in the foreground. False: it is to go again. */
    synchronized boolean came() {
        there = true;
        coming = false;
        return !unwanted;
    }

    /** It is gone, or goes now. */
    synchronized void went() {
        there = false;
    }
}
