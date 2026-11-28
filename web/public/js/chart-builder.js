import { performApiGetRequest, DateUtils } from './helper.js';

const DESCO_API_BASE_URL='https://prepaid.desco.org.bd/api';
const ACC_AND_MET_NO='accountNo=41277213&meterNo=030519004438'; // Provide at least on of the following: accountNo, meterNo

async function renderChart() {
    try {
        renderAccountSummary();
        renderRechargeHistory();
        showDailyUsage();
        showMonthlyUsage();

    } catch (error) {
        console.error("Error building chart:", error);
    }
}

async function renderAccountSummary() {
    const url = `${DESCO_API_BASE_URL}/unified/customer/getBalance?${ACC_AND_MET_NO}`;
    const jsonResponse = await performApiGetRequest(url);

    if (!jsonResponse || jsonResponse.code !== 200 || !jsonResponse.data) {
        console.error("Invalid balance data received.");
        return;
    }

    const data = jsonResponse.data;

    document.getElementById('val-balance').innerText = '৳ ' + data.balance.toFixed(2);
    document.getElementById('val-readingTime').innerText = data.readingTime;
    document.getElementById('val-accountNo').innerText = data.accountNo;
    document.getElementById('val-meterNo').innerText = data.meterNo;
    document.getElementById('val-consumption').innerText = '৳ ' + data.currentMonthConsumption.toFixed(2);
}

async function renderRechargeHistory() {
    var dateTo = new Date();
    var dateFrom = DateUtils.addMonths(dateTo, -3);
    dateTo = DateUtils.dateToString(dateTo);
    dateFrom = DateUtils.dateToString(dateFrom);

    const url = `${DESCO_API_BASE_URL}/unified/customer/getRechargeHistory?${ACC_AND_MET_NO}&dateFrom=${dateFrom}&dateTo=${dateTo}`;
    const jsonResponse = await performApiGetRequest(url);

    const tbody = document.getElementById('history-tbody');
    tbody.innerHTML = '';

    jsonResponse.data.forEach(record => {
        const cleanDate = record.rechargeDate.replace('.0', '');
        const tokensArray = record.tokenNo ? record.tokenNo.split(',') : [];

        const formatToken = (tokenStr) => {
            const cleanToken = tokenStr.trim();
            const chunks = cleanToken.match(/.{1,4}/g);
            return chunks ? chunks.join('-') : cleanToken;
        };

        const tokenHTMLList = tokensArray.map(token => `<li>${formatToken(token)}</li>`).join('');
        const tokenClipboardText = tokensArray.map(token => formatToken(token)).join('\n');

        const tr = document.createElement('tr');
        tr.innerHTML = `
            <td>${cleanDate}</td>
            <td>
                <strong>Total: ৳ ${record.totalAmount}</strong><br>
                <span style="color: #888; font-size: 0.85rem;">Energy: ৳ ${record.energyAmount}</span>
            </td>
            <td>
                <ul class="token-list">
                    ${tokenHTMLList}
                </ul>
            </td>
            <td>
                <button class="copy-btn" data-tokens="${tokenClipboardText}">Copy</button>
            </td>
        `;

        tbody.appendChild(tr);
    });

    const copyButtons = document.querySelectorAll('.copy-btn');

    copyButtons.forEach(btn => {
        btn.addEventListener('click', async (event) => {
            const textToCopy = event.target.getAttribute('data-tokens');

            try {
                await navigator.clipboard.writeText(textToCopy);

                const originalText = event.target.innerText;
                event.target.innerText = 'Copied!';
                event.target.style.backgroundColor = '#4bc0c0';

                setTimeout(() => {
                    event.target.innerText = originalText;
                    event.target.style.backgroundColor = '';
                }, 2000);

            } catch (err) {
                console.error('Failed to copy text: ', err);
                alert("Clipboard copy failed. Please copy manually.");
            }
        });
    });
}

async function showDailyUsage() {
    var toDate = new Date();
    var fromDate = DateUtils.monthStringToDate(DateUtils.dateToMonthString(toDate));

    toDate = DateUtils.dateToString(toDate);
    fromDate = DateUtils.dateToString(fromDate);

    const url = `${DESCO_API_BASE_URL}/unified/customer/getCustomerDailyConsumption?${ACC_AND_MET_NO}&dateFrom=${fromDate}&dateTo=${toDate}`;
    const json = await performApiGetRequest(url);

    const dataList = json.data;

    const dates = [];
    const dailyTaka = [];
    const accumulatedTaka = [];

    for (let i = 0; i < dataList.length; i++) {
        const currentDay = dataList[i];

        dates.push(currentDay.date);
        accumulatedTaka.push(currentDay.consumedTaka);

        if (i === 0) {
            dailyTaka.push(0);
        } else {
            const previousDay = dataList[i - 1];
            const dailyUsage = currentDay.consumedTaka - previousDay.consumedTaka;
            dailyTaka.push(Number(dailyUsage.toFixed(2)));
        }
    }

    const totalDailySum = dailyTaka.reduce((sum, val) => sum + val, 0);
    const validDaysCount = dailyTaka.length - 1;
    const averageDaily = validDaysCount > 0 ? (totalDailySum / validDaysCount) : 0;
    const averageArray = dates.map(() => Number(averageDaily.toFixed(2)));

    const ctx1 = document.getElementById('daily-1');

    new Chart(ctx1, {
        type: 'bar',
        data: {
            labels: dates,
            datasets: [
                {
                    type: 'bar',
                    label: 'Daily Consumed (Tk)',
                    data: dailyTaka,
                    backgroundColor: '#36a2eb',
                    yAxisID: 'y'
                },
                {
                    type: 'line',
                    label: 'Average Daily (Tk)',
                    data: averageArray,
                    borderColor: '#ff9f40',
                    borderDash: [5, 5],
                    pointRadius: 0,
                    borderWidth: 2,
                    yAxisID: 'y'
                }
            ]
        },
        options: {
            responsive: true,
            interaction: {
                mode: 'index',
                intersect: false,
            },
            scales: {
                y: {
                    beginAtZero: true,
                    title: {
                        display: true,
                        text: 'Amount (Taka)'
                    }
                }
            }
        },
        plugins: [customBackgroundColor],
    });

    const ctx2 = document.getElementById('daily-2');
    new Chart(ctx2, {
        type: 'bar',
        data: {
            labels: dates,
            datasets: [
                {
                    type: 'line',
                    label: 'Accumulated (Tk)',
                    data: accumulatedTaka,
                    borderColor: '#ff6384',
                    backgroundColor: '#ff6384',
                    tension: 0.3,
                    yAxisID: 'y'
                }
            ]
        },
        options: {
            responsive: true,
            interaction: {
                mode: 'index',
                intersect: false,
            },
            scales: {
                y: {
                    beginAtZero: true,
                    title: {
                        display: true,
                        text: 'Amount (Taka)'
                    }
                }
            }
        },
        plugins: [customBackgroundColor],
    });
}

async function showMonthlyUsage() {
    var monthTo = new Date();
    var monthFrom = DateUtils.addMonths(monthTo, -12);

    monthTo = DateUtils.dateToMonthString(monthTo);
    monthFrom = DateUtils.dateToMonthString(monthFrom);

    const url = `${DESCO_API_BASE_URL}/unified/customer/getCustomerMonthlyConsumption?${ACC_AND_MET_NO}&&monthFrom=${monthFrom}&monthTo=${monthTo}`;
    const json = await performApiGetRequest(url);

    const dataList = json.data;

    const dates = [];
    const monthlyTaka = [];
    const accumulatedTaka = [];

    for (let i = 0; i < dataList.length; i++) {
        const currentMonth = dataList[i];

        dates.push(currentMonth.month);
        accumulatedTaka.push(currentMonth.consumedTaka);

        if (i === 0) {
            monthlyTaka.push(0);
        } else {
            const previousMonth = dataList[i - 1];
            const dailyUsage = currentMonth.consumedTaka - previousMonth.consumedTaka;
            monthlyTaka.push(Number(dailyUsage.toFixed(2)));
        }
    }

    const totalDailySum = monthlyTaka.reduce((sum, val) => sum + val, 0);
    const validMonthsCount = monthlyTaka.length - 1;
    const averageMonthly = validMonthsCount > 0 ? (totalDailySum / validMonthsCount) : 0;
    const averageArray = dates.map(() => Number(averageMonthly.toFixed(2)));

    const ctx1 = document.getElementById('monthly-1');

    new Chart(ctx1, {
        type: 'bar',
        data: {
            labels: dates,
            datasets: [
                {
                    type: 'bar',
                    label: 'Monthly Consumed (Tk)',
                    data: monthlyTaka,
                    backgroundColor: '#36a2eb',
                    yAxisID: 'y'
                },
                {
                    type: 'line',
                    label: 'Average Monthly (Tk)',
                    data: averageArray,
                    borderColor: '#ff9f40',
                    borderDash: [5, 5],
                    pointRadius: 0,
                    borderWidth: 2,
                    yAxisID: 'y'
                }
            ]
        },
        options: {
            responsive: true,
            interaction: {
                mode: 'index',
                intersect: false,
            },
            scales: {
                y: {
                    beginAtZero: true,
                    title: {
                        display: true,
                        text: 'Amount (Taka)'
                    }
                }
            }
        },
        plugins: [customBackgroundColor],
    });

    const ctx2 = document.getElementById('monthly-2');
    new Chart(ctx2, {
        type: 'bar',
        data: {
            labels: dates,
            datasets: [
                {
                    type: 'line',
                    label: 'Accumulated (Tk)',
                    data: accumulatedTaka,
                    borderColor: '#ff6384',
                    backgroundColor: '#ff6384',
                    tension: 0.3,
                    yAxisID: 'y'
                }
            ]
        },
        options: {
            responsive: true,
            interaction: {
                mode: 'index',
                intersect: false,
            },
            scales: {
                y: {
                    beginAtZero: true,
                    title: {
                        display: true,
                        text: 'Amount (Taka)'
                    }
                }
            }
        },
        plugins: [customBackgroundColor],
    });
}

const customBackgroundColor = {
    id: 'customCanvasBackgroundColor',
    beforeDraw: (chart, args, options) => {
        const { ctx } = chart;
        ctx.save();
        ctx.globalCompositeOperation = 'destination-over';
        ctx.fillStyle = options.color || '#1e1e1e';
        ctx.fillRect(0, 0, chart.width, chart.height);
        ctx.restore();
    }
};

function downloadChart(canvasId, filename) {
    const canvas = document.getElementById(canvasId);
    const imageURL = canvas.toDataURL('image/png');
    const downloadLink = document.createElement('a');
    downloadLink.href = imageURL;
    downloadLink.download = filename;
    document.body.appendChild(downloadLink);
    downloadLink.click();
    document.body.removeChild(downloadLink);
}

document.getElementById('downloadAllBtn').addEventListener('click', () => {
    const individualButtons = document.querySelectorAll('.export-btn:not(#downloadAllBtn)');

    individualButtons.forEach((button, index) => {
        setTimeout(() => {
            button.click();
        }, index * 500);

    });
});

document.getElementById('exportBtn-1').addEventListener('click', () => {
    downloadChart('daily-1', 'desco_usage_chart-daily-1.png');
});

document.getElementById('exportBtn-2').addEventListener('click', () => {
    downloadChart('daily-2', 'desco_usage_chart-daily-2.png');
});

document.getElementById('exportBtn-3').addEventListener('click', () => {
    downloadChart('monthly-1', 'desco_usage_chart-monthly-1.png');
});

document.getElementById('exportBtn-4').addEventListener('click', () => {
    downloadChart('monthly-2', 'desco_usage_chart-monthly-2.png');
});

renderChart();
