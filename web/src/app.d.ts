declare global {
	namespace App {
		interface PageState {
			/** Marks the history entry made for a selection: going back ends the selection. */
			selecting?: string;
			story?: string;
			/** A menu open as a sheet on a phone: going back closes it (K801). */
			sheet?: string;
			/** A folder opened on a link's page or in the vault: back goes up to the one before (K912). */
			folder?: string;
		}
	}
}

export {};
