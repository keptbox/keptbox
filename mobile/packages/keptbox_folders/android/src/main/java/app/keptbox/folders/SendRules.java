package app.keptbox.folders;

import java.util.Arrays;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;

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
     * that one has to be left first, also by what waits for Wi-Fi: asked for Wi-Fi now, Android would say yes at once, again
     * and again.
     */
    static Listen listens(boolean waitsWifi, boolean away, boolean onWifi) {
        if (away && onWifi) return Listen.LEAVING_WIFI;
        return away || waitsWifi ? Listen.WIFI : Listen.NOTHING;
    }

    /**
     * Why a run is worth starting before anyone looks for new photos, or null. [forWifi]: the last run stopped for want of Wi-Fi.
     * Its photos are not new any more, and with nobody asking for them here they stayed behind on the Wi-Fi they had waited
     * for, until the next photo or for hours (2026-12-27).
     */
    static String waits(boolean timeCame, boolean left, boolean stopped, boolean plugged, boolean forWifi, boolean onWifi) {
        if (timeCame) return "the set time has passed";
        if (left) return "something was left";
        if (stopped && plugged) return "stopped until the charger came";
        return forWifi && onWifi ? "something waited for Wi-Fi" : null;
    }

    /** How a run is asked for: as urgent work that shows itself, without a word until it has begun, or not at all. */
    enum How { SHOWN, QUIET, NOT }

    /**
     * From what the server says before anything is asked for ({@link ServerThere}). Only its yes lets a run show itself before it
     * has begun. It does not answer: the first time a quiet run makes sure, which has more patience and writes down that the
     * server is out of reach ([away]). From then on nothing is started for as long as it is silent, but once in a while
     * ([overdue]): outside, each photo woke the whole app for half a minute to find out the same (the owner, 2026-12-27).
     */
    static How how(ServerThere.Says says, boolean check, boolean away, boolean overdue) {
        if (says == ServerThere.Says.NO && away && !overdue) return How.NOT;
        return says == ServerThere.Says.YES && !check ? How.SHOWN : How.QUIET;
    }

    /** Whether it goes as urgent work. The regular check has nobody waiting for it; below Android 12 urgent work shows itself. */
    static boolean urgent(boolean check, How how, boolean away, int sdk) {
        return !check && (how == How.SHOWN || sdk >= 31 && !away);
    }

    /** New photos may go on Wi-Fi only, and there is none: nothing is started to find that out. */
    static boolean waitsForWifi(boolean photo, boolean dataToo, boolean onWifi) {
        return photo && !dataToo && !onWifi;
    }

    /** How long Stop holds with nothing else saying so: as the app has it (photosAtLeast). */
    static final long STOP_MS = 6 * 60 * 60 * 1000L;

    /**
     * Whether the person's Stop holds, for new photos too: until the charger is on, or for a while. The run found out the same, after
     * it had woken the whole app and shown itself at each photo. [at]: when they said so, 0 if they did not. A clock set back
     * says nothing of how long ago that was, and it counts as long enough.
     */
    static boolean stopped(long at, boolean plugged, long now) {
        return at > 0 && !plugged && now - at < STOP_MS && at - now <= 5 * 60 * 1000L;
    }

    /**
     * Whether a run is asked for as another ends: something [came] that none has looked at. [now]: how the photos are, as the phone says it;
     * [asked]: how they were as one was asked for that way before, so that nothing goes round in a circle.
     */
    static boolean cameMeanwhile(boolean came, String now, String asked) {
        return came && !now.equals(asked);
    }

    /**
     * By their numbers alone, whether there is a newer photo or film than those seen. A camera that works on a photo for a while hides it
     * from others, and one taken after it may be shown first, with the higher number: that one is missed here. From Android 11 the
     * gallery's own count says it ({@link PhotoNews#changed}).
     */
    static boolean newer(long image, long video, long seenImage, long seenVideo) {
        return image > seenImage || video > seenVideo;
    }

    /**
     * Whether what is asked for now goes in place of one that has begun before and waits out a pause. Android stops a run as its
     * network goes, and tries it again after a pause that doubles each time, up to five hours: at the edge of a Wi-Fi's reach a few
     * minutes made hours of it, and each new photo and each Wi-Fi asked in vain, as one was there already (2026-12-27).
     * [died]: it was not stopped, its process went with it. A run that brings the app down must not begin anew with whatever
     * the app hears of as it comes back; only a photo, a button and a set time get past that one.
     */
    static boolean takesOver(boolean died, String source) {
        return !died || source.equals("photo") || source.equals("button") || source.equals("time");
    }

    /** Longer than this after a photo was taken, or a run asked for, this phone's own jobs are late. */
    static final long LATE_S = 20;
    private static final long NOT_THE_JOBS_S = 12 * 60 * 60;

    /**
     * Whether the phone was late in saying that a photo was taken: seconds since then. The usual is 4 to 12. A phone that was off,
     * or whose clock was set, says nothing of its jobs, and one that saves its battery holds them back on purpose.
     */
    static boolean late(long seconds, boolean saver) {
        return !saver && seconds > LATE_S && seconds < NOT_THE_JOBS_S;
    }

    /** Phones that stop apps, and hold their jobs back, on top of what Android does: those whose maker has a page of its own for it (BackgroundSettings has the same names). */
    private static final Set<String> STRICT = new HashSet<>(Arrays.asList("samsung", "xiaomi", "redmi", "poco", "huawei", "honor", "oppo", "realme", "oneplus", "vivo", "iqoo"));

    /**
     * Whether the app listens for new photos itself, with its quiet notification. Without freedom from battery limits always:
     * Android may hold its jobs back. With it on the phones of some makers, which hold them back all the same, and wherever they
     * were seen to come late. Only to wait for a late one would leave the first photo on each such phone late (the owner's Samsung,
     * 2026-12-27); and jobs that come on time beside the service prove nothing for the time without it.
     */
    static boolean listensItself(boolean watch, boolean free, String maker, boolean late) {
        return !free || watch && (late || maker != null && STRICT.contains(maker.toLowerCase(Locale.ROOT)));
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
