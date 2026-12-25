package app.keptbox.folders;

/**
 * When a run in the background shows itself. Urgent work must show a notification from its first moment below Android
 * 12, and that is before anyone knows whether the server answers: away from home "Getting the backup ready" stood there
 * at every new photo and every try, with nothing to send to (the owner, 2026-12-21). So after a run that could not reach
 * the server the next ones are quiet, until one gets through.
 */
final class SendRules {
    private SendRules() {}

    /** Below this a phone without a charger keeps what is left for the person. */
    static final int LOW_BATTERY = 15;

    /** Why what starts by itself rests, or null: a nearly empty battery, or the phone's own battery saver. Level below 0: not known. */
    static String rests(boolean plugged, int level, boolean saver, boolean byHand) {
        if (plugged) return null;
        if (level >= 0 && level <= LOW_BATTERY) return "waits: battery low";
        return saver && !byHand ? "waits: battery saver" : null;
    }

    /** What Android is asked to say of the network. */
    enum Listen { NOTHING, WIFI, LEAVING_WIFI }

    /**
     * What to listen for. Something may wait for Wi-Fi by its own settings. And after a run that could not reach the server
     * ([away]) coming home shows as Wi-Fi coming on: a try at that moment, not at the next one of those that come less and
     * less often, up to an hour later (the owner, 2026-12-25). On a Wi-Fi already, where the server does not answer either,
     * that one has to be left first: asked for Wi-Fi now, Android would say yes at once, again and again.
     */
    static Listen listens(boolean waitsWifi, boolean away, boolean onWifi) {
        if (waitsWifi) return Listen.WIFI;
        if (!away) return Listen.NOTHING;
        return onWifi ? Listen.LEAVING_WIFI : Listen.WIFI;
    }

    /** Whether it goes as urgent work. The regular check has nobody waiting for it. */
    static boolean urgent(boolean check, boolean away) {
        return !check && !away;
    }

    /** Whether the app may put work of its own in the foreground from the background. */
    private static boolean may(int sdk, boolean free) {
        return sdk < 31 || free;
    }

    /** In the foreground at once, before it is known what there is to do. */
    static boolean showsAtOnce(boolean check, boolean quiet, int sdk, boolean free) {
        return !check && !quiet && may(sdk, free);
    }

    /** A quiet one that got through and has begun: now there is something to say, and Android ends other work at ten minutes. */
    static boolean showsWhenItBegins(boolean quiet, int sdk, boolean free) {
        return quiet && may(sdk, free);
    }
}
