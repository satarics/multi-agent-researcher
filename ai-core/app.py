from fastapi import FastAPI, HTTPException
from pydantic import BaseModel
import threading
import time
import re
import sys
import os
import uuid
import subprocess

sys.path.append(os.path.dirname(os.path.abspath(__file__)))

app = FastAPI(title="Multi-Agent Researcher - Colab Backend")
tasks_store = {}

class TaskRequest(BaseModel):
    session_id: str
    query: str

class TaskResponse(BaseModel):
    task_id: str
    status: str
    message: str

@app.get("/")
async def root():
    return {"status": "alive", "service": "colab-agents"}

@app.post("/run-research", response_model=TaskResponse)
async def run_research(task: TaskRequest):
    try:
        task_id = str(uuid.uuid4())
        tasks_store[task_id] = {
            "session_id": task.session_id,
            "logs": [],
            "status": "running",
            "final_report": None,
            "quality_score": None
        }

        def worker():
            try:
                from core import run_agent_research
                run_agent_research(task_id, task.session_id, task.query, tasks_store)
            except Exception as e:
                print(f"Ошибка в потоке агентов: {e}")
                if task_id in tasks_store:
                    tasks_store[task_id]["status"] = "failed"
                    tasks_store[task_id]["logs"].append({
                        "agent_name": "System",
                        "step_type": "error",
                        "content": f"Критическая ошибка агентов: {str(e)}"
                    })

        thread = threading.Thread(target=worker, daemon=True)
        thread.start()

        return TaskResponse(
            task_id=task_id,
            status="started",
            message=f"Исследование запущено для сессии {task.session_id}"
        )
    except Exception as e:
        raise HTTPException(status_code=500, detail=str(e))

@app.get("/tasks/{task_id}/logs")
async def get_task_logs(task_id: str, offset: int = 0):
    if task_id not in tasks_store:
        raise HTTPException(status_code=404, detail="Task not found")
    
    task_data = tasks_store[task_id]
    new_logs = task_data["logs"][offset:]
    
    return {
        "logs": new_logs,
        "status": task_data["status"],
        "final_report": task_data["final_report"],
        "quality_score": task_data["quality_score"],
        "next_offset": offset + len(new_logs)
    }

def run_cloudflare_tunnel():
    if not os.path.exists("cloudflared"):
        subprocess.run([
            'wget', '-q', '-O', 'cloudflared',
            'https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64'
        ])
        subprocess.run(['chmod', '+x', 'cloudflared'])
    
    process = subprocess.Popen(
        ['./cloudflared', 'tunnel', '--url', 'http://localhost:8000'],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True
    )
    
    for line in process.stdout:
        if 'trycloudflare.com' in line:
            url_match = re.search(r'https://[a-zA-Z0-9\-]+\.trycloudflare\.com', line)
            if url_match:
                public_url = url_match.group(0)
                print(f"\nПубличный URL для Go-бэкенда: {public_url}\n")
                break

if __name__ == "__main__":
    import uvicorn
    print("Запуск Cloudflare Tunnel...")
    threading.Thread(target=run_cloudflare_tunnel, daemon=True).start()
    time.sleep(5)
    print("Запуск FastAPI сервера на порту 8000...")
    uvicorn.run(app, host="0.0.0.0", port=8000)