import 'i18n.dart';
import 'phone.dart' show onIOS;

/// What the two systems call or do differently, said as the phone in hand does it.
({String lockWhen, String askFinger, String askLock, String useFinger, String vaultOpens, String noLock, String askedOnce, String notRead, String galleryLeaves, String leavesGallery, String bothTrashes}) get phoneWords => onIOS
    ? (
        lockWhen: t('Face ID, Touch ID or the passcode when it opens'),
        askFinger: t('Use Face ID or Touch ID.'),
        askLock: t('Use Face ID, Touch ID or the passcode.'),
        useFinger: t('Use Face ID or Touch ID'),
        vaultOpens: t('The vault now opens with Face ID or Touch ID.'),
        noLock: t('This iPhone has no passcode, so anyone could open it. Set one in Settings first.'),
        askedOnce: t('Asked once on this iPhone. After that Face ID, Touch ID or the passcode opens it.'),
        notRead: t('That was not recognised. Try again, or use the vault password.'),
        // iOS lets no app delete a photo for good: it stays in Recently Deleted, which has a lock of its own.
        galleryLeaves: t('They are then shown nowhere else, and synced devices remove their copies. They leave their albums, and links to them stop working. iOS asks before their copies leave this iPhone\'s photos, and keeps them in Recently Deleted for 30 days: delete them there too if nobody may see them.'),
        leavesGallery: t('They leave this iPhone\'s photos for KeptBox\'s own storage. iOS asks, and keeps them in Recently Deleted for 30 days: delete them there too if nobody may see them.'),
        bothTrashes: t('Both trashes keep them for 30 days. iOS asks once more.'),
      )
    : (
        lockWhen: t('Fingerprint or PIN when it opens'),
        askFinger: t('Use your fingerprint.'),
        askLock: t('Use your fingerprint or the phone\'s lock.'),
        useFinger: t('Use fingerprint'),
        vaultOpens: t('The vault now opens with your fingerprint.'),
        noLock: t('This phone has no screen lock, so anyone could open it. Set a PIN, a pattern or a fingerprint in the phone\'s settings first.'),
        askedOnce: t('Asked once on this phone. After that your fingerprint or the phone\'s PIN opens it.'),
        notRead: t('The fingerprint was not read. Try again, or use the vault password.'),
        galleryLeaves: t('They are then shown nowhere else, and synced devices remove their copies. They leave their albums, and links to them stop working. Their copies in this phone\'s gallery are deleted for good: Android asks.'),
        leavesGallery: t('They leave this phone\'s gallery for KeptBox\'s own storage and are shown nowhere else: Android asks.'),
        bothTrashes: t('Both trashes keep them for 30 days. Android asks once more.'),
      );
