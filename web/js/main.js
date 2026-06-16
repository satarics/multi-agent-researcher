document.addEventListener("DOMContentLoaded", () => {
    console.log("Multi-Agent Researcher initialized");

    const startBtn = document.getElementById("submitBtn");
    const queryInput = document.getElementById("queryInput");
    const logsBox = document.getElementById("logsStream");
    const reportBox = document.getElementById("reportBox");
    const statusBadge = document.getElementById("statusBadge");
    const exportBtn = document.getElementById("exportBtn");

    let eventSource = null;
    let statusInterval = null;
    let currentSessionId = null;

    function appendLogCard(agentName, stepType, content) {
        const card = document.createElement("div");
        card.className = `log-card agent-${agentName}`;
        card.innerHTML = `
            <div class="log-header">
                <span class="agent-name">${agentName}</span>
                <span class="step-type">${stepType}</span>
            </div>
            <div class="log-content">${content}</div>
        `;
        logsBox.appendChild(card);
        logsBox.scrollTop = logsBox.scrollHeight;
    }

    function connectToLogStream(sessionId) {
        if (eventSource) eventSource.close();
        eventSource = new EventSource(`/api/v1/sessions/${sessionId}/stream`);

        eventSource.onmessage = (event) => {
            const data = event.data;

            if (data.startsWith("REPORT_READY:")) {
                const jsonStr = data.replace("REPORT_READY: ", "");
                statusBadge.innerText = "Завершено";
                statusBadge.className = "status-badge status-completed";
                exportBtn.style.display = "inline-block";

                try {
                    const report = JSON.parse(jsonStr);
                    let html = `<div class="smart-report">`;
                    html += `<h3>Резюме</h3><p>${report.summary || "Нет данных"}</p>`;
                    html += `<h3>Ключевые выводы</h3><ul>`;
                    (report.key_findings || []).forEach(finding => {
                        html += `<li>${finding}</li>`;
                    });
                    html += `</ul>`;
                    html += `<h3>Источники</h3><ul>`;
                    (report.sources || []).forEach(src => {
                        html += `<li class="source-item">${src}</li>`;
                    });
                    html += `</ul>`;
                    html += `<div class="critic-box"><strong>Замечания Критика:</strong> ${report.critic_notes || "Нет замечаний"}</div>`;
                    html += `<div class="recommendation-box"><strong>Итоговая рекомендация:</strong> ${report.final_recommendation || "Нет данных"}</div>`;
                    html += `</div>`;
                    reportBox.innerHTML = html;
                } catch (e) {
                    console.error("Ошибка парсинга отчета:", e);
                    reportBox.innerHTML = `<pre>${jsonStr}</pre>`;
                }

                if (eventSource) eventSource.close();
                loadHistory();
                return;
            }

            try {
                const logData = JSON.parse(data);
                appendLogCard(logData.agent_name, logData.step_type.toUpperCase(), logData.content);
            } catch (e) {
                appendLogCard("System", "INFO", data);
            }
        };
    }

    async function loadHistory() {
        try {
            const res = await fetch("/api/v1/sessions");
            const sessions = await res.json();
            const historyList = document.getElementById("historyList");

            if (!sessions || sessions.length === 0) {
                historyList.innerHTML = '<p class="history-empty">История пуста. Запустите первое исследование!</p>';
                return;
            }

            historyList.innerHTML = "";
            sessions.forEach(session => {
                const item = document.createElement("div");
                item.className = "history-item";
                if (session.id === currentSessionId) item.classList.add("active");
                
                const queryText = session.user_query.length > 35 
                    ? session.user_query.substring(0, 35) + "..." 
                    : session.user_query;
                
                item.textContent = queryText;
                item.title = session.user_query;
                item.addEventListener("click", () => loadSessionFromDB(session.id));
                historyList.appendChild(item);
            });
        } catch (err) {
            console.error("Ошибка загрузки истории:", err);
        }
    }

    async function loadSessionFromDB(sessionId) {
        currentSessionId = sessionId;
        logsBox.innerHTML = "";
        reportBox.innerText = "Загрузка данных из базы...";
        statusBadge.innerText = "Загрузка...";
        statusBadge.className = "status-badge";
        exportBtn.style.display = "none";

        try {
            const res = await fetch(`/api/v1/sessions/${sessionId}`);
            const sessionData = await res.json();

            statusBadge.innerText = sessionData.status === "completed" ? "Завершено" : "В процессе";
            statusBadge.className = `status-badge ${sessionData.status === "completed" ? "status-completed" : "status-active"}`;

            if (sessionData.logs && sessionData.logs.length > 0) {
                sessionData.logs.forEach(log => {
                    appendLogCard(log.agent_name, log.step_type.toUpperCase(), log.content);
                });
            }

            if (sessionData.report && sessionData.report.final_text) {
                reportBox.innerHTML = sessionData.report.final_text.replace(/\n/g, "<br>");
                exportBtn.style.display = "inline-block";
            } else {
                reportBox.innerText = "Отчет еще не сформирован...";
            }
            loadHistory();
        } catch (err) {
            console.error("Ошибка загрузки сессии:", err);
        }
    }

    exportBtn.addEventListener("click", () => {
        if (currentSessionId) {
            window.open(`/api/v1/sessions/${currentSessionId}/export`, "_blank");
        }
    });

    startBtn.addEventListener("click", async () => {
        const query = queryInput.value.trim();
        if (!query) return alert("Введите поисковый запрос!");

        logsBox.innerHTML = "";
        reportBox.innerText = "Ожидание формирования финального отчета...";
        statusBadge.innerText = "Запуск...";
        statusBadge.className = "status-badge status-active";
        exportBtn.style.display = "none";

        try {
            const response = await fetch("/api/v1/sessions", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ query: query })
            });
            const result = await response.json();
            currentSessionId = result.session_id;
            
            connectToLogStream(currentSessionId);

            if (statusInterval) clearInterval(statusInterval);
            statusInterval = setInterval(async () => {
                const res = await fetch(`/api/v1/sessions/${currentSessionId}`);
                const sessionData = await res.json();

                if (sessionData.status === "completed") {
                    clearInterval(statusInterval);
                    statusBadge.innerText = "Завершено";
                    statusBadge.className = "status-badge status-completed";
                    if (sessionData.report && sessionData.report.final_text) {
                        reportBox.innerHTML = sessionData.report.final_text.replace(/\n/g, "<br>");
                        exportBtn.style.display = "inline-block";
                    }
                    if (eventSource) eventSource.close();
                    loadHistory();
                }
            }, 2000);
        } catch (error) {
            console.error("Ошибка:", error);
            statusBadge.innerText = "Ошибка";
            appendLogCard("System", "ERROR", `Ошибка: ${error.message}`);
        }
    });

    loadHistory();
});