// Page state is how "Add and listen" tells the reader to start narrating without putting a flag in the URL:
// it survives the navigation and not a reload, so reopening a document never narrates it again by surprise.
declare global {
  namespace App {
    interface PageState {
      listen?: boolean;
    }
  }
}

export {};
