import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";

interface PrivacyDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (isPrivate: boolean) => void;
  isPrivate: boolean;
}

// The server generates a random access key for private images; nothing to type here.
const PrivacyDialog = ({
  open,
  onOpenChange,
  onConfirm,
  isPrivate,
}: PrivacyDialogProps) => (
  <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent>
      <DialogHeader>
        <DialogTitle>
          {isPrivate ? "Make Image Public" : "Make Image Private"}
        </DialogTitle>
        <DialogDescription>
          {isPrivate
            ? "Anyone with the image URL will be able to view it."
            : "The plain image URL will stop working. Only the private link (which contains a random key) will show the image. Making it private again later creates a new link."}
        </DialogDescription>
      </DialogHeader>
      <DialogFooter>
        <Button variant="outline" onClick={() => onOpenChange(false)}>
          Cancel
        </Button>
        <Button
          onClick={() => {
            onConfirm(!isPrivate);
            onOpenChange(false);
          }}
        >
          {isPrivate ? "Make Public" : "Make Private"}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
);

export default PrivacyDialog;
