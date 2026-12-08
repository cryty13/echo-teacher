import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { DialoguePage } from "./dialogue/DialoguePage";
import { LessonPage } from "./lesson/LessonPage";
import "./base.css";

// Two pages, chosen by the path the Go server served: "/" and "/dialogo".
const page = location.pathname.replace(/\/+$/, "") === "/dialogo" ? <DialoguePage /> : <LessonPage />;

createRoot(document.getElementById("root")!).render(<StrictMode>{page}</StrictMode>);
