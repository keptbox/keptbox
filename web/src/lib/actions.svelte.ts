// Actions of the folder currently on screen, so the sidebar's "New" menu and
// keyboard shortcuts can act on it.

type FolderActions = {
	newFolder: () => void;
	newText: () => void;
	uploadFiles: () => void;
	uploadFolder: () => void;
	add: () => void; // the Add sheet (K1308)
};

class CurrentFolder {
	actions = $state<FolderActions | null>(null);
}

export const currentFolder = new CurrentFolder();
